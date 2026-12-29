// context.go is the identity side of a tool call: the headers the hub left on
// the request carried onto the tool's context, and the admin gate the one
// write tool of the observation asks before it touches the group list.

package mcp

import (
	"context"
	"net/http"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/mark3labs/mcp-go/mcp"
)

// requestContext carries the hub's headers onto a tool call's context: the
// caller the hub described (a user's call), the credential the hub minted for
// whoever is behind the request, and the invocation an agent's call belongs to.
// Reading the headers is all this does: a value that cannot be used leaves the
// context as it came, because a caller must not lose a tool call over a header
// the hub wrote.
func requestContext(ctx context.Context, r *http.Request) context.Context {
	if caller, ok := hub.CallerFromRequest(r); ok {
		ctx = hub.WithCaller(ctx, caller)
	}
	if cred := hub.CredentialFromRequest(r); cred != "" {
		ctx = hub.WithCredential(ctx, cred)
	}
	// InvocationIDFromRequest has already matched the header against the shape
	// the hub sends, so a value that is really a blob never rides along to a
	// log line or a filename downstream.
	if id := hub.InvocationIDFromRequest(r); id != "" {
		ctx = hub.WithInvocationID(ctx, id)
	}
	return ctx
}

// adminCaller is the write tools' gate at the tool's door: a credential, and an
// admin user behind it — the two checks the routes' adminGate makes, in the same
// order, so an operator who would get a refusal from the console gets the same
// refusal from the tool. The group list decides what every reader of the plugin
// sees, so its save is an admin's alone.
func adminCaller(ctx context.Context) (*hub.Caller, *mcp.CallToolResult) {
	if refused := requireCredential(ctx); refused != nil {
		return nil, refused
	}
	caller, ok := hub.CallerFromContext(ctx)
	if !ok || caller.Kind != "user" || !caller.IsAdmin {
		return nil, mcp.NewToolResultError("admin only")
	}
	return &caller, nil
}
