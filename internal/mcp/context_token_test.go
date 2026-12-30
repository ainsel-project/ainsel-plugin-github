package mcp

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

func signedMCPContextToken(t *testing.T, key *hub.Key, now time.Time, mutate func(jwt.MapClaims)) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss": hub.ContextTokenIssuer, "aud": "github", "iat": now.Unix(),
		"exp": now.Add(time.Minute).Unix(), "pluginId": "github",
		"kind": "user", "sub": "user-1", "username": "verified-alice",
		"isAdmin": true, "permissions": []string{}, "groups": []any{},
		"invocationId": "inv-1234abcd",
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

func TestSignedContextReachesMCPTool(t *testing.T) {
	dir := t.TempDir()
	material := bytes.Repeat([]byte("m"), 32)
	if err := os.WriteFile(filepath.Join(dir, "current"), material, 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := hub.NewKey(material)
	if err != nil {
		t.Fatal(err)
	}
	verifier := hub.NewContextVerifier("github", dir)
	url, st := observeURL(t, observedAgents(), verifier)
	now := time.Now()
	token := signedMCPContextToken(t, key, now, nil)
	header := http.Header{
		hub.ContextTokenHeader:   {token},
		"X-Ainsel-Credential":    {"scoped"},
		"X-Ainsel-Context":       {"unsigned-context-must-not-win"},
		"X-Ainsel-Invocation-Id": {"unsigned-invocation"},
	}

	text, isError := callTool(t, header, url, 1, "observe_update", map[string]any{
		"groups": []string{observedGroup},
	})
	if isError {
		t.Fatalf("observe_update with verified admin failed: %s", text)
	}
	groups, err := st.ObservedGroups(t.Context())
	if err != nil {
		t.Fatalf("read observed groups: %v", err)
	}
	if len(groups) != 1 || groups[0] != observedGroup {
		t.Fatalf("observed groups = %v, want %q", groups, observedGroup)
	}

	for _, kind := range []string{"agent", "plugin"} {
		t.Run(kind, func(t *testing.T) {
			agentToken := signedMCPContextToken(t, key, now, func(claims jwt.MapClaims) {
				claims["kind"] = kind
				claims["sub"] = kind + ":bot"
				claims["username"] = ""
				claims["isAdmin"] = true
			})
			agentHeader := http.Header{
				hub.ContextTokenHeader: {agentToken},
				"X-Ainsel-Credential":  {"scoped"},
			}
			text, isError := callTool(t, agentHeader, url, 2, "observe_update", map[string]any{
				"groups": []string{},
			})
			if !isError || !strings.Contains(text, "admin only") {
				t.Fatalf("non-user admin result = %q, isError %v", text, isError)
			}
		})
	}

	// A missing or invalid token fails before the tool, even when all the
	// legacy headers and the callback credential are present.
	for _, tc := range []struct {
		name  string
		token string
	}{
		{name: "missing"},
		{name: "invalid", token: "not-a-jwt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"observe_update","arguments":{"groups":[]}}}`
			req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("X-Ainsel-Credential", "scoped")
			req.Header.Set("X-Ainsel-Context", "unsigned")
			req.Header.Set("X-Ainsel-Invocation-Id", "inv-1234abcd")
			if tc.token != "" {
				req.Header.Set(hub.ContextTokenHeader, tc.token)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", res.StatusCode)
			}
		})
	}
}
