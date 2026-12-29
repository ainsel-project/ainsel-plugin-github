// Package server wires the plugin's HTTP surface: the manifest it describes
// itself with, the health check the deployment probes, the embedded UI bundle
// the console loads, the backend API, and the
// MCP endpoint. Everything is served from one mux on one port, which is what a
// plugin container is.
package server

import (
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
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

	// Hub is the hub the API calls back to — for the caller's data the plugin does
	// not have of its own, read as that caller. Nil leaves those calls out, which is
	// how a plugin run on its own (with no HUB_URL) answers: the same routes, less to
	// report.
	Hub hub.Client
}

// New builds the handler for every route the plugin serves. Unknown paths are
// 404 — a plugin owns its namespace and has nothing to fall back on.
//
// `api` is the plugin's own API, served under the manifest's api.basePath; it is nil when
// the plugin serves none. The MCP transport stays a Config field (cfg.MCP).
func New(cfg Config, api http.Handler) http.Handler {
	mux := http.NewServeMux()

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
		mux.Handle(apiBasePath+"/", api)
	}

	if cfg.MCP != nil {
		// No method pattern: the streamable-HTTP transport uses GET, POST and
		// DELETE on the same path.
		mux.Handle("/mcp", cfg.MCP)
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
