// Command plugin runs the github plugin: it serves the embedded manifest,
// a health check, the embedded UI bundle, the backend API and
// the MCP endpoint from one port. The plugin only observes: it reads the work
// of the agents in the AInsel groups an admin lists in the console or over MCP,
// and never provisions anything nor talks to GitHub itself.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	github "github.com/ainsel-project/ainsel-plugin-github"
	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/manifest"
	"github.com/ainsel-project/ainsel-plugin-github/internal/mcp"
	"github.com/ainsel-project/ainsel-plugin-github/internal/server"
	"github.com/ainsel-project/ainsel-plugin-github/internal/store"
	pluginapi "github.com/ainsel-project/ainsel/shared/api/plugin"
)

// shutdownTimeout bounds the graceful shutdown, so a stuck request cannot hold
// the pod past the point Kubernetes wants it gone.
const shutdownTimeout = 10 * time.Second

// Request timeouts for the server. Without them a connection that opens and
// never finishes its request (Slowloris) holds a goroutine and a fd forever,
// and a plugin has no other client than the hub to negotiate that with.
//
// WriteTimeout is the ceiling on one response, an open SSE stream included, so
// a plugin whose tool call streams for longer raises it (or moves the long
// stream to its own handler) rather than losing the call at 30s.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("plugin: %v", err)
	}
}

func run() error {
	// Parse the embedded manifest once, at startup: a plugin whose manifest
	// does not validate is broken at its root, and the version the API reports
	// comes from it so the two can never disagree.
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		return fmt.Errorf("embedded manifest is invalid: %w", err)
	}

	// The manifest is what the hub proxies by and the mounts are what this
	// binary serves; if a rename moved one and not the other, the plugin would
	// start Ready and answer nothing. Refuse to start instead.
	if err := server.CheckManifestRoutes(m); err != nil {
		return fmt.Errorf("manifest paths do not match the routes the server mounts: %w", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Where the plugin reaches the hub to ask about the caller and read the
	// work. In the cluster the chart sets it to the hub's Service; unset — a
	// plugin run on its own — there is no hub to reach and the plugin answers
	// what it can without one. The client is left a nil interface rather than a
	// nil *HTTPClient held in an interface, so a caller's "is there a hub"
	// check reads true.
	var hubTransport *hub.Transport
	if t := hub.NewTransport(os.Getenv("HUB_URL")); t != nil {
		hubTransport = t
	}
	var hubClient hub.Client
	if hubTransport != nil {
		hubClient = hub.NewHTTPClient(hubTransport)
	}

	// The plugin's own database: the event-subject cache and the groups it
	// observes.
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	st, err := store.Open(dataDir)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("store: %v", err)
		}
	}()

	// The GitHub every link the work routes hand out is built from the one
	// target the chart names, so an Enterprise Server install links to its own
	// host and never to github.com.
	target := forge.Target{Kind: os.Getenv("GITHUB_TARGET_KIND"), Host: os.Getenv("GITHUB_HOST")}

	// The work read path: the hub to ask, the event-subject cache, the GitHub
	// every link is built from, and the groups to observe. One service, two
	// callers: the routes below and the MCP work tools ask it the same
	// questions, so a route and a tool cannot give two pictures of the same
	// week.
	//
	// The store is the group source: the observed groups live in the same
	// database, read per request, so a group saved over the API or MCP is a
	// group the next read observes without a restart.
	workService := api.NewWorkService(hubClient, st, target, st)

	// The observed-groups service the routes and the MCP tools share: the same
	// store the read path reads, so a save is a save whoever typed it.
	observeService := api.NewObserveService(st, hubClient)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The subject cache is pruned on a ticker: subjects of events older than
	// any page's window answer a question no page asks any more.
	go pruneSubjects(ctx, st)

	apiHandler := api.NewAPI(api.Routes(workService, observeService))

	// A 1.2 manifest opts into signed caller-context tokens. The server also
	// derives this rule from the manifest, so a direct mount cannot silently
	// fall back to unsigned identity; pre-1.2 manifests keep the legacy path.
	var contextVerifier *hub.ContextVerifier
	if required, _ := pluginapi.AtLeast(m.PluginAPI, "1.2"); required {
		contextVerifier = hub.NewContextVerifier(m.ID)
	}

	srv := &http.Server{
		Addr:              ":" + port,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		Handler: server.New(server.Config{
			ManifestJSON: github.ManifestJSON,
			UI:           github.UI(),
			MCP: mcp.NewHandler(m.Version, mcp.Deps{
				Hub:     hubTransport,
				Store:   st,
				Work:    workService,
				Observe: observeService,
			}),
			Version:         m.Version,
			ContextVerifier: contextVerifier,
			Hub:             hubClient,
		}, apiHandler),
	}

	serveErr := make(chan error, 1)
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	go func() {
		log.Printf("plugin %s listening on %s", m.ID, srv.Addr)
		// ErrServerClosed is the expected result of Shutdown, not a failure.
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		log.Printf("signal received, shutting down (up to %s for in-flight requests)", shutdownTimeout)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// subjectRetention is how long a cached event subject is kept: past it, the event is
// older than any window a page reads — the work list goes back 30 days at most — and its
// subject answers a question no page asks any more.
const subjectRetention = 45 * 24 * time.Hour

// subjectPruner is the store's prune, as the periodic pass asks it.
type subjectPruner interface {
	PruneSubjects(ctx context.Context, before time.Time) (int64, error)
}

// pruneSubjects empties the subject cache of what no page can ask about any more: once
// when the plugin starts, so one that restarts often does not carry a stale cache
// between restarts, and then once a day until the plugin is told to stop. A prune that
// fails is logged rather than fatal: the cache is a speed, and stale entries are a
// slower answer, not a wrong one.
func pruneSubjects(ctx context.Context, st subjectPruner) {
	prune := func() {
		if n, err := st.PruneSubjects(ctx, time.Now().Add(-subjectRetention)); err != nil {
			log.Printf("event subject prune: %v", err)
		} else if n > 0 {
			log.Printf("event subject prune: removed %d subject(s)", n)
		}
	}
	prune()

	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prune()
		}
	}
}
