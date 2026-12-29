// tools.go is the shared shape of a tool call's answer: the small argument
// readers and the answer helpers the work and observation tools use.

package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

// numberOf reads a required issue/pull number.
func numberOf(req mcp.CallToolRequest) (int, string) {
	n, err := req.RequireInt("number")
	if err != nil {
		return 0, err.Error()
	}
	if n <= 0 {
		return 0, "number must be a positive issue or pull request number"
	}
	return n, ""
}

// formatTime writes a moment for a caller to read, and empty string for the
// zero time — a run with no recorded moment has no moment to name, and
// year 1 is not it.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// readOnlyHints states the read tools' annotations rather than leaving them to
// the defaults, which a client reads as the worst case: an absent hint is
// destructive. These tools change nothing and answer the same for the same
// arguments.
func readOnlyHints() mcp.ToolOption {
	return func(t *mcp.Tool) {
		mcp.WithReadOnlyHintAnnotation(true)(t)
		mcp.WithDestructiveHintAnnotation(false)(t)
		mcp.WithIdempotentHintAnnotation(true)(t)
		mcp.WithOpenWorldHintAnnotation(true)(t)
	}
}

// writeHints is the same statement for the tools that change something: they
// are not read-only and none of them destroys anything a caller could not undo
// (a group list is replaced, never deleted). Idempotence is the caller's to
// know: the group list's save is a replacement, so it lands in the same place
// twice.
func writeHints(idempotent bool) mcp.ToolOption {
	return func(t *mcp.Tool) {
		mcp.WithReadOnlyHintAnnotation(false)(t)
		mcp.WithDestructiveHintAnnotation(false)(t)
		mcp.WithIdempotentHintAnnotation(idempotent)(t)
		mcp.WithOpenWorldHintAnnotation(true)(t)
	}
}

// jsonResult hands a tool's answer back as one text part holding JSON: the
// shape a calling agent parses, rather than prose it has to squint at.
func jsonResult(v any) (*mcp.CallToolResult, error) {
	body, err := json.Marshal(v)
	if err != nil {
		// Every value written here is marshable by construction; a failure is
		// a bug in this package, and says so as a tool error rather than a
		// panic.
		return mcp.NewToolResultError("could not encode the answer"), nil
	}
	return mcp.NewToolResultText(string(body)), nil
}

// decodeArg reads one structured argument by re-encoding it into dst: the client
// sends JSON, mcp-go hands it over as maps and slices, and this turns it back into
// the service's types, refusing unknown keys.
func decodeArg(req mcp.CallToolRequest, name string, dst any) error {
	raw, ok := req.GetArguments()[name]
	if !ok || raw == nil {
		return fmt.Errorf("%s is required", name)
	}
	body, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("%s: %v", name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%s: %v", name, err)
	}
	return nil
}
