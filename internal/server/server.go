// Package server wires the plugin's HTTP surface: the manifest it describes
// itself with, the health check the deployment probes, the embedded UI bundle
// the console loads, the backend API, and the
// MCP endpoint. Everything is served from one mux on one port, which is what a
// plugin container is.
package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	pluginapi "github.com/ainsel-project/ainsel/shared/api/plugin"
)

// Config is what the server needs to serve. ManifestJSON, UI and Skills are the
// embedded assets from the root package; MCP is the streamable-HTTP handler,
// nil until the plugin has one, in which case /mcp is simply not there.
type Config struct {
	// ManifestJSON is the manifest body served at GET /ainsel-plugin.json,
	// byte for byte.
	ManifestJSON []byte

	// UI is the built UI bundle, served under GET /ui/. Nil serves no UI.
	UI fs.FS

	// MCP is the MCP endpoint, mounted at /mcp for any method. Nil leaves the
	// path a 404.
	MCP http.Handler

	// Version is the plugin's version, reported by the API. It comes from the
	// manifest, so the two cannot disagree.
	Version string

	// ContextVerifier enables the 1.2 signed caller-context contract. When it
	// is nil, New enables one for a 1.2 manifest and leaves pre-1.2 manifests
	// on the legacy header contract.
	ContextVerifier *hub.ContextVerifier

	// Hub is the hub the API calls back to — for the caller's data the plugin does
	// not have of its own, read as that caller. Nil leaves those calls out, which is
	// how a plugin run on its own (with no HUB_URL) answers: the same routes, less to
	// report.
	Hub hub.Client
}

// contextVerifiableHandler is implemented by the API mux. It lets the server
// install a verifier on declared routes only, preserving the mux's 404 for an
// unknown path under the API prefix.
type contextVerifiableHandler interface {
	WithContextVerifier(*hub.ContextVerifier) http.Handler
}

// New builds the handler for every route the plugin serves. Unknown paths are
// 404 — a plugin owns its namespace and has nothing to fall back on.
//
// `api` is the plugin's own API, served under the manifest's api.basePath; it is nil when
// the plugin serves none. The MCP transport stays a Config field (cfg.MCP).
func New(cfg Config, api http.Handler) http.Handler {
	mux := http.NewServeMux()
	verifier := cfg.ContextVerifier
	if verifier == nil {
		// The manifest is the opt-in signal used by the hub. Keep that rule
		// here too, so a direct server mount cannot accidentally fall back to
		// unsigned identity for a 1.2 plugin.
		var identity struct {
			ID        string `json:"id"`
			PluginAPI string `json:"pluginApi"`
		}
		if err := json.Unmarshal(cfg.ManifestJSON, &identity); err != nil {
			// An unreadable manifest must not silently disable authentication.
			// An empty plugin id makes every token fail verification.
			verifier = hub.NewContextVerifier("")
		} else if required, err := pluginapi.AtLeast(identity.PluginAPI, "1.2"); err != nil {
			// Likewise, an invalid version must not fall back to legacy headers.
			verifier = hub.NewContextVerifier("")
		} else if required {
			verifier = hub.NewContextVerifier(identity.ID)
		}
	}
	protect := func(handler http.Handler) http.Handler {
		if verifier == nil {
			return handler
		}
		return verifier.Wrap(handler)
	}

	mux.HandleFunc("GET /ainsel-plugin.json", func(w http.ResponseWriter, r *http.Request) {
		// The hub compares and stores this body, so it is written as-is
		// rather than re-encoded from a parsed manifest.
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(cfg.ManifestJSON)
	})

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})

	if cfg.UI != nil {
		mux.Handle("GET /ui/", serveTree("/ui", cfg.UI, nil))
	}

	// The plugin's own API, at the manifest's api.basePath — the same prefix
	// CheckManifestRoutes holds the manifest to. The console reaches it as
	// /api/v1/plugins/github/api/work, but the hub rewrites the upstream path off the
	// manifest's api.basePath before it proxies the request, so what arrives here is
	// /api/work: the routes declare the paths they are reached at and nothing is
	// stripped. A path under the prefix that no route declares stays the api handler's
	// own 404 rather than reaching some other handler.
	if api != nil {
		if verifier != nil {
			if verifiable, ok := api.(contextVerifiableHandler); ok {
				api = verifiable.WithContextVerifier(verifier)
			} else {
				api = protect(api)
			}
		}
		mux.Handle(apiBasePath+"/", api)
	}

	if cfg.MCP != nil {
		// No method pattern: the streamable-HTTP transport uses GET, POST and
		// DELETE on the same path. The verifier wraps this one handler; the
		// manifest, health and UI routes above remain public.
		handler := cfg.MCP
		if verifier != nil {
			if verifiable, ok := handler.(contextVerifiableHandler); ok {
				handler = verifiable.WithContextVerifier(verifier)
			} else {
				handler = protect(handler)
			}
		}
		mux.Handle("/mcp", handler)
	}

	// ServeMux answers a request whose path is not clean with a redirect to the
	// cleaned path, which turns "/ui/../ainsel-plugin.json" into a redirect that
	// does serve the manifest. Such requests are rejected here instead, before
	// any route gets to rewrite them.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains(strings.Split(r.URL.Path, "/"), "..") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// serveTree serves tree under prefix (written without its trailing slash) and
// never lists a directory. Neither the UI bundle nor the skill documents have an
// index document, so the stock file server would answer a directory with a
// listing advertising what the plugin embeds; a directory is treated like any
// other missing file and is a 404.
func serveTree(prefix string, tree fs.FS, contentTypes map[string]string) http.Handler {
	files := http.StripPrefix(prefix, http.FileServerFS(tree))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The dot-dot guard in New has already run, so this path has no ".."
		// segment to outsmart the lookup below. Cleaning it puts the name in
		// the form fs.FS wants: "/skills/guide/" and "/skills/guide" both become
		// "guide", which is the directory that must not be listed.
		name := path.Clean("/" + strings.TrimPrefix(r.URL.Path, prefix))
		if name == "/" {
			http.NotFound(w, r)
			return
		}
		if info, err := fs.Stat(tree, strings.TrimPrefix(name, "/")); err == nil && info.IsDir() {
			http.NotFound(w, r)
			return
		}
		if ct := contentTypes[strings.ToLower(path.Ext(name))]; ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		files.ServeHTTP(w, r)
	})
}
