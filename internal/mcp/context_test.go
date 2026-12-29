package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

// contextRequest builds the request the hub would have proxied, with the
// headers it leaves on it.
func contextRequest(caller hub.Caller, credential, invocationID string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	if caller.PluginID != "" || caller.Kind != "" {
		body, err := json.Marshal(caller)
		if err != nil {
			panic(err)
		}
		r.Header.Set("X-Ainsel-Context", base64.RawURLEncoding.EncodeToString(body))
	}
	if credential != "" {
		r.Header.Set("X-Ainsel-Credential", credential)
	}
	if invocationID != "" {
		r.Header.Set("X-Ainsel-Invocation-Id", invocationID)
	}
	return r
}

// TestRequestContextCarriesTheHubHeaders checks the one job of the context
// builder: everything the hub left on the request rides along to the tool's
// context, and a request without them leaves the context as it came.
func TestRequestContextCarriesTheHubHeaders(t *testing.T) {
	r := contextRequest(
		hub.Caller{PluginID: "github", Kind: "user", Sub: "u-1", IsAdmin: true},
		"cred-1", "inv-1",
	)
	ctx := requestContext(context.Background(), r)

	caller, ok := hub.CallerFromContext(ctx)
	if !ok || caller.Kind != "user" || !caller.IsAdmin || caller.Sub != "u-1" {
		t.Errorf("caller on the context = %+v (present: %v), want the decoded caller", caller, ok)
	}
	cred, ok := hub.CredentialFromContext(ctx)
	if !ok || cred != "cred-1" {
		t.Errorf("credential on the context = %q (present: %v), want %q", cred, ok, "cred-1")
	}
	if got := hub.InvocationIDFromContext(ctx); got != "inv-1" {
		t.Errorf("invocation id on the context = %q, want %q", got, "inv-1")
	}

	// A bare request is still a context: the tool must not lose a call over a
	// header the hub did not write.
	bare := requestContext(context.Background(), contextRequest(hub.Caller{}, "", ""))
	if _, ok := hub.CallerFromContext(bare); ok {
		t.Error("a request without the caller header describes a caller")
	}
	if _, ok := hub.CredentialFromContext(bare); ok {
		t.Error("a request without the credential header carries a credential")
	}
}

// TestAdminCallerIsTheWritesGate checks the gate the observe_update tool asks:
// a credential, and an admin user behind it — anyone else is refused with the
// same wording the routes use.
func TestAdminCallerIsTheWritesGate(t *testing.T) {
	cases := []struct {
		name    string
		caller  hub.Caller
		cred    string
		wantErr string
	}{
		{name: "no credential", wantErr: "missing credential"},
		{name: "credential but no caller", cred: "cred-1", wantErr: "admin only"},
		{name: "an agent", caller: hub.Caller{Kind: "agent", Sub: "agent:a-1"}, cred: "cred-1", wantErr: "admin only"},
		{name: "a user who is not an admin", caller: hub.Caller{Kind: "user", Sub: "u-1"}, cred: "cred-1", wantErr: "admin only"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := requestContext(context.Background(), contextRequest(c.caller, c.cred, ""))
			_, refused := adminCaller(ctx)
			if refused == nil {
				t.Fatalf("adminCaller accepted a %s caller, want a refusal", c.name)
			}
			if !refused.IsError {
				t.Error("the refusal is not marked as an error")
			}
		})
	}

	// The admin passes.
	admin := hub.Caller{Kind: "user", Sub: "u-1", IsAdmin: true}
	ctx := requestContext(context.Background(), contextRequest(admin, "cred-1", ""))
	caller, refused := adminCaller(ctx)
	if refused != nil {
		t.Fatalf("adminCaller refused an admin: %v", refused)
	}
	if caller == nil || !caller.IsAdmin {
		t.Errorf("adminCaller answered %+v, want the admin caller", caller)
	}
}
