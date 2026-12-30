package server

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	github "github.com/ainsel-project/ainsel-plugin-github"
)

// testUI is a UI bundle with two assets — one at the root and one in a
// subdirectory — so the /ui/ routes can be checked without a build step.
func testUI() fs.FS {
	return fstest.MapFS{
		"index.js":         &fstest.MapFile{Data: []byte("export const NowPage = 1")},
		"assets/index.css": &fstest.MapFile{Data: []byte(":root{}")},
	}
}

// legacyManifestJSON keeps routing tests focused on the pre-1.2 contract. The
// shipped manifest is 1.2, whose API and MCP routes require a signed token.
func legacyManifestJSON(t *testing.T) []byte {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(github.ManifestJSON, &body); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	body["pluginApi"] = "1.1"
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode manifest: %v", err)
	}
	return data
}

// TestServerRoutes walks every route the plugin serves, including the ones a
// stranger will probe: a directory must not be listed, and a request aimed at
// the manifest through /ui/ must not end up serving it.
func TestServerRoutes(t *testing.T) {
	h := New(Config{
		ManifestJSON: github.ManifestJSON,
		UI:           testUI(),
		Version:      "0.1.0",
	}, nil)

	tests := []struct {
		name string
		// Fields with a want* of "" leave that part unchecked.
		method       string
		target       string
		header       http.Header // what the hub would have left on the request
		wantStatus   int
		wantBody     string // exact body, for the bytes served as-is
		wantContains string // substring of the body, for everything else
		wantType     string // Content-Type prefix
	}{
		{
			name:       "manifest is served verbatim",
			method:     http.MethodGet,
			target:     "/ainsel-plugin.json",
			wantStatus: http.StatusOK,
			wantBody:   string(github.ManifestJSON),
			wantType:   "application/json",
		},
		{
			name:       "manifest is not served for other methods",
			method:     http.MethodPost,
			target:     "/ainsel-plugin.json",
			wantStatus: http.StatusMethodNotAllowed,
		},
		{
			name:       "health check",
			method:     http.MethodGet,
			target:     "/healthz",
			wantStatus: http.StatusOK,
			wantBody:   "ok",
		},
		{
			name:       "ui asset",
			method:     http.MethodGet,
			target:     "/ui/index.js",
			wantStatus: http.StatusOK,
			wantBody:   "export const NowPage = 1",
			wantType:   "text/javascript",
		},
		{
			name:       "nested ui asset",
			method:     http.MethodGet,
			target:     "/ui/assets/index.css",
			wantStatus: http.StatusOK,
			wantBody:   ":root{}",
			wantType:   "text/css",
		},
		{
			name:       "missing ui asset",
			method:     http.MethodGet,
			target:     "/ui/missing.js",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "ui root is not listed",
			method:     http.MethodGet,
			target:     "/ui/",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "ui subdirectory is not listed",
			method:     http.MethodGet,
			target:     "/ui/assets/",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "ui cannot serve the manifest by traversal",
			method:     http.MethodGet,
			target:     "/ui/../ainsel-plugin.json",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "unknown path",
			method:     http.MethodGet,
			target:     "/nope",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "mcp without a handler",
			method:     http.MethodPost,
			target:     "/mcp",
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.target, nil)
			for name, values := range tt.header {
				for _, v := range values {
					req.Header.Add(name, v)
				}
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			res := rec.Result()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q, location %q)",
					res.StatusCode, tt.wantStatus, rec.Body.String(), res.Header.Get("Location"))
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
			if tt.wantContains != "" && !strings.Contains(rec.Body.String(), tt.wantContains) {
				t.Errorf("body %q does not contain %q", rec.Body.String(), tt.wantContains)
			}
			if tt.wantType != "" && !strings.HasPrefix(res.Header.Get("Content-Type"), tt.wantType) {
				t.Errorf("Content-Type = %q, want prefix %q", res.Header.Get("Content-Type"), tt.wantType)
			}
		})
	}
}

// TestAPIRoutesAreMountedAtTheManifestsBasePath is the half of the mount this file
// otherwise leaves unproven: CheckManifestRoutes pins the manifest's api.basePath to the
// prefix New mounts at, but nothing here showed a request arriving at a declared route —
// and a mount that strips too little (or too much) stays invisible until the console calls
// a route and gets a 404 back.
//
// The path a request arrives at is the manifest's and not the hub's: the console asks the
// hub at /api/v1/plugins/github/api/work and the hub proxies that to the plugin at
// api.basePath + "/" + rest, so /api/work is what reaches the mux — which is why the mount
// is the declared prefix and the declared paths need no stripping.
func TestAPIRoutesAreMountedAtTheManifestsBasePath(t *testing.T) {
	mcp := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	h := New(Config{
		ManifestJSON: legacyManifestJSON(t),
		UI:           testUI(),
		MCP:          mcp,
		Version:      "0.1.0",
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/work" {
			t.Errorf("the api handler was reached at %q, want the declared path", r.URL.Path)
		}
		_, _ = io.WriteString(w, "ok")
	}))

	// Every other surface the mux served is still served once the api mount is there:
	// the mount is one prefix, not a catch-all in front of the rest.
	for _, target := range []string{"/healthz", "/ainsel-plugin.json", "/ui/index.js", "/mcp"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s served %d before the api route was checked", target, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/work", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("api route served %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}

	// A path that is not under the api prefix is nobody's route — the api handler
	// mounting "/api/" must not have swallowed the mux's other patterns or gained one of
	// its own outside the prefix.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/work", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/work served %d, want 404", rec.Code)
	}
}

// TestServerMCPRoutesToHandler checks the other side of the /mcp route: once a
// handler is configured it receives the request, whatever the method — the MCP
// streamable-HTTP transport uses GET, POST and DELETE on one path.
func TestServerMCPRoutesToHandler(t *testing.T) {
	reached := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	h := New(Config{
		ManifestJSON: legacyManifestJSON(t),
		UI:           testUI(),
		MCP:          reached,
		Version:      "0.1.0",
	}, nil)

	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/mcp", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Result().StatusCode != http.StatusAccepted {
				t.Fatalf("status = %d, want %d (body %q)", rec.Result().StatusCode, http.StatusAccepted, rec.Body.String())
			}
		})
	}
}

// TestServerWithoutUI checks that a server built without a UI bundle still
// serves the manifest and health check instead of panicking on a nil fs.FS. The
// same holds for a server without a skill tree: nothing is served under
// /skills/ rather than something half-embedded.
func TestServerWithoutUI(t *testing.T) {
	h := New(Config{ManifestJSON: legacyManifestJSON(t), Version: "0.1.0"}, nil)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Result().StatusCode, http.StatusOK)
	}

	req = httptest.NewRequest(http.MethodGet, "/ui/index.js", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusNotFound {
		t.Errorf("status for /ui/index.js = %d, want %d", rec.Result().StatusCode, http.StatusNotFound)
	}

	req = httptest.NewRequest(http.MethodGet, "/skills/guide/SKILL.md", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusNotFound {
		t.Errorf("status for /skills/guide/SKILL.md = %d, want %d", rec.Result().StatusCode, http.StatusNotFound)
	}
}
