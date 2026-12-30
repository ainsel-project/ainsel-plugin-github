package server

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	github "github.com/ainsel-project/ainsel-plugin-github"
	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

func signedServerContextToken(t *testing.T, key *hub.Key, pluginID string, now time.Time, mutate func(jwt.MapClaims)) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss": hub.ContextTokenIssuer, "aud": pluginID, "iat": now.Unix(),
		"exp": now.Add(time.Minute).Unix(), "pluginId": pluginID,
		"kind": "user", "sub": "user-1", "username": "verified-user",
		"isAdmin": true, "permissions": []string{}, "groups": []any{},
		"invocationId": "inv-1",
	}
	if mutate != nil {
		mutate(claims)
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = key.ID
	signed, err := token.SignedString(key.Secret)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func signedCallerResponse(w http.ResponseWriter, r *http.Request) {
	caller, ok := hub.CallerFromRequest(r)
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Path == "/api/observe" && !caller.IsAdmin {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	credential := hub.CredentialFromRequest(r)
	if credential == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_, _ = fmt.Fprintf(w, "%s|%s|%s", caller.Username, hub.InvocationIDFromRequest(r), credential)
}

func TestSignedContextProtectsAPIAndMCPButNotPublicRoutes(t *testing.T) {
	dir := t.TempDir()
	material := bytes.Repeat([]byte("s"), 32)
	if err := os.WriteFile(filepath.Join(dir, "current"), material, 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := hub.NewKey(material)
	if err != nil {
		t.Fatal(err)
	}
	verifier := hub.NewContextVerifier("github", dir)
	apiHandler := api.NewAPI([]api.Route{
		{Pattern: "GET /api/work", Handler: signedCallerResponse},
		{Pattern: "GET /api/observe", Handler: signedCallerResponse},
	})
	h := New(Config{
		ManifestJSON:    github.ManifestJSON,
		UI:              testUI(),
		MCP:             http.HandlerFunc(signedCallerResponse),
		Version:         "0.1.0",
		ContextVerifier: verifier,
	}, apiHandler)
	now := time.Now()
	token := signedServerContextToken(t, key, "github", now, nil)

	request := func(method, target, tokenValue string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		if tokenValue != "" {
			req.Header.Set(hub.ContextTokenHeader, tokenValue)
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}

	for _, target := range []string{"/healthz", "/ainsel-plugin.json", "/ui/index.js"} {
		if res := request(http.MethodGet, target, "", nil); res.Code != http.StatusOK {
			t.Fatalf("public %s status = %d", target, res.Code)
		}
	}
	if res := request(http.MethodGet, "/api/not-a-route", "", nil); res.Code != http.StatusNotFound {
		t.Fatalf("unknown API path status = %d, want 404", res.Code)
	}
	for _, tokenValue := range []string{"", "not-a-jwt"} {
		for _, target := range []string{"/api/work", "/mcp"} {
			res := request(http.MethodGet, target, tokenValue, map[string]string{
				"X-Ainsel-Credential": "scoped",
				"X-Ainsel-Context":    "unsigned",
			})
			if res.Code != http.StatusUnauthorized {
				t.Fatalf("unsigned %s status = %d, want 401", target, res.Code)
			}
		}
	}

	res := request(http.MethodGet, "/api/work", token, map[string]string{
		"X-Ainsel-Credential":    "scoped",
		"X-Ainsel-Context":       "unsigned",
		"X-Ainsel-Invocation-Id": "legacy-invocation",
	})
	if res.Code != http.StatusOK || res.Body.String() != "verified-user|inv-1|scoped" {
		t.Fatalf("verified API response = %d %q", res.Code, res.Body.String())
	}
	res = request(http.MethodPost, "/mcp", token, map[string]string{
		"X-Ainsel-Credential": "scoped",
	})
	if res.Code != http.StatusOK || res.Body.String() != "verified-user|inv-1|scoped" {
		t.Fatalf("verified MCP response = %d %q", res.Code, res.Body.String())
	}

	agentToken := signedServerContextToken(t, key, "github", now, func(claims jwt.MapClaims) {
		claims["kind"] = "agent"
		claims["sub"] = "agent:bot"
		claims["username"] = ""
		claims["isAdmin"] = true
	})
	res = request(http.MethodGet, "/api/observe", agentToken, map[string]string{
		"X-Ainsel-Credential": "scoped",
	})
	if res.Code != http.StatusForbidden {
		t.Fatalf("agent with forged admin claim status = %d, want 403", res.Code)
	}
}

func TestServerFailsClosedWhenManifestCannotEnableVerifier(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manifest string
	}{
		{name: "malformed manifest", manifest: `{"id":`},
		{name: "invalid plugin api", manifest: `{"id":"github","pluginApi":"invalid","version":"0.1.0"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := New(Config{
				ManifestJSON: []byte(tc.manifest),
				Version:      "0.1.0",
			}, api.NewAPI([]api.Route{{Pattern: "GET /api/work", Handler: signedCallerResponse}}))
			req := httptest.NewRequest(http.MethodGet, "/api/work", nil)
			req.Header.Set("X-Ainsel-Credential", "scoped")
			res := httptest.NewRecorder()
			h.ServeHTTP(res, req)
			if res.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", res.Code)
			}
		})
	}
}

func TestLegacyManifestKeepsUnsignedHeaders(t *testing.T) {
	legacyCaller := base64.RawURLEncoding.EncodeToString([]byte(`{"pluginId":"github","kind":"user","sub":"legacy-user","username":"legacy-user","isAdmin":true}`))
	handler := http.HandlerFunc(signedCallerResponse)
	h := New(Config{
		ManifestJSON: legacyManifestJSON(t),
		MCP:          handler,
		Version:      "0.1.0",
	}, api.NewAPI([]api.Route{{Pattern: "GET /api/work", Handler: signedCallerResponse}}))
	for _, target := range []string{"/api/work", "/mcp"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("X-Ainsel-Credential", "scoped")
		req.Header.Set("X-Ainsel-Context", legacyCaller)
		req.Header.Set("X-Ainsel-Invocation-Id", "legacy-inv")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != http.StatusOK || res.Body.String() != "legacy-user|legacy-inv|scoped" {
			t.Fatalf("legacy %s response = %d %q", target, res.Code, res.Body.String())
		}
	}
}
