package mcp

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

// wantToolNames is every tool the endpoint lists, whatever the caller turns out
// to be: the six routes of Routes() each have exactly one tool here, and nothing
// else. The manifest's mcp.audience names the same set by hand: nothing compares
// the two lists, so a tool added here is a tool to declare in
// ainsel-plugin.json too, or the hub filters it out of the list it was shown for.
var wantToolNames = []string{
	"list_now",
	"list_work",
	"get_work_item",
	"get_invocation_work",
	"observe_get",
	"observe_update",
}

// rpcError is the JSON-RPC error object, reported instead of a result when the
// server rejects a request.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// rpcMessage is one JSON-RPC 2.0 reply, of the kind both the plain-JSON and the
// SSE form of a streamable-HTTP response carry.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      float64         `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

// call posts one JSON-RPC request to the endpoint and returns the reply whose
// id matches. The streamable-HTTP transport answers with either a bare JSON
// body or an SSE stream whose data lines carry the messages, so both shapes are
// unwrapped here rather than assumed.
func call(t *testing.T, url string, id int, method string, params any) rpcMessage {
	return callWith(t, nil, url, id, method, params)
}

// callWith is call with headers on the request — which is how a caller that
// reached the plugin through the hub is simulated: the hub leaves the caller's
// context on the request the transport builds its tool context from.
func callWith(t *testing.T, header http.Header, url string, id int, method string, params any) rpcMessage {
	t.Helper()

	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s: %v", method, err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for name, values := range header {
		for _, v := range values {
			req.Header.Add(name, v)
		}
	}
	// The transport negotiates on these two: it answers with JSON or with an
	// event stream, and a client that does not advertise both gets a 406.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", method, err)
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("post %s: status = %d, want 200 (body %q)", method, res.StatusCode, b)
	}

	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read reply to %s: %v", method, err)
	}

	var messages []rpcMessage
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		// An event stream carries the messages one per "data:" line; event names,
		// ids, comments and blank separators carry no payload.
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			var msg rpcMessage
			if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &msg); err != nil {
				t.Fatalf("decode reply line %q: %v", line, err)
			}
			messages = append(messages, msg)
		}
		if err := scanner.Err(); err != nil {
			t.Fatalf("read reply to %s: %v", method, err)
		}
	} else if trimmed := strings.TrimSpace(string(raw)); strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &messages); err != nil {
			t.Fatalf("decode reply batch %q: %v", raw, err)
		}
	} else {
		var msg rpcMessage
		if err := json.Unmarshal([]byte(trimmed), &msg); err != nil {
			t.Fatalf("decode reply %q: %v", raw, err)
		}
		messages = append(messages, msg)
	}
	if len(messages) == 0 {
		t.Fatalf("post %s: reply carried no JSON-RPC message (body %q)", method, raw)
	}

	// A stream may carry more than one message (a notification reply alongside
	// the response), so the one asked for is picked by id.
	msg := messages[0]
	for _, m := range messages {
		if int(m.ID) == id {
			msg = m
			break
		}
	}
	if msg.Error != nil {
		t.Fatalf("%s: jsonrpc error %d: %s", method, msg.Error.Code, msg.Error.Message)
	}
	return msg
}

// callResult decodes the result of a successful request into v.
func callResult(t *testing.T, url string, id int, method string, params any, v any) {
	t.Helper()

	msg := call(t, url, id, method, params)
	if len(msg.Result) == 0 {
		t.Fatalf("%s: reply has no result (id %v)", method, msg.ID)
	}
	if err := json.Unmarshal(msg.Result, v); err != nil {
		t.Fatalf("%s: decode result: %v", method, err)
	}
}

// callTool posts one tools/call and answers with its first text part and whether
// the result is an error.
func callTool(t *testing.T, header http.Header, url string, id int, tool string, args map[string]any) (string, bool) {
	t.Helper()

	params := map[string]any{"name": tool}
	if args != nil {
		params["arguments"] = args
	}
	msg := callWith(t, header, url, id, "tools/call", params)

	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(msg.Result, &res); err != nil {
		t.Fatalf("decode %s result: %v", tool, err)
	}
	if len(res.Content) == 0 || res.Content[0].Type != "text" {
		t.Fatalf("%s result carried no text part: %s", tool, msg.Result)
	}
	return res.Content[0].Text, res.IsError
}

// adminHeaders is the hub's own way of saying who is calling: the context header
// for an admin user, the flag the write tools' gate reads.
func adminHeaders(t *testing.T) http.Header {
	t.Helper()

	body, err := json.Marshal(map[string]any{
		"pluginId": "github", "kind": "user", "sub": "u-1",
		"isAdmin": true,
	})
	if err != nil {
		t.Fatalf("marshal context: %v", err)
	}
	h := http.Header{}
	h.Set("X-Ainsel-Credential", "cred-admin")
	h.Set("X-Ainsel-Context", base64.RawURLEncoding.EncodeToString(body))
	return h
}

// setupHeaders is the hub's own way of saying who is calling: the context header
// for a user, with the admin flag the write tools' gate reads.
func setupHeaders(t *testing.T, admin bool, groups []hub.Group) http.Header {
	t.Helper()

	body, err := json.Marshal(map[string]any{
		"pluginId": "github", "kind": "user", "sub": "u-1",
		"isAdmin": admin, "groups": groups,
	})
	if err != nil {
		t.Fatalf("marshal context: %v", err)
	}
	h := http.Header{}
	h.Set("X-Ainsel-Credential", "cred-user")
	h.Set("X-Ainsel-Context", base64.RawURLEncoding.EncodeToString(body))
	return h
}

// userHeaders is a plain user's caller: a credential and a caller that is not
// an admin.
func userHeaders(t *testing.T) http.Header {
	t.Helper()
	return setupHeaders(t, false, nil)
}

// agentHeaders is an agent's call: a credential and an invocation, and no caller —
// the plugin reads that caller back from the hub when a tool needs it.
func agentHeaders() http.Header {
	h := http.Header{}
	h.Set("X-Ainsel-Credential", "cred-agent")
	h.Set("X-Ainsel-Invocation-Id", "inv-1")
	return h
}

// TestEndpoint walks the endpoint the way a client does: it opens the
// connection and lists what the plugin offers. It runs over real HTTP rather
// than against the library's in-process transport, because what the plugin
// ships is the HTTP handler — mounting and all. tools/list answers with every
// tool to a caller that sent nothing at all — that is what the hub's lister
// looks like, arriving with the plugin's own credential and no context — and
// the manifest's mcp.audience is what filters the list down afterwards.
func TestEndpoint(t *testing.T) {
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{}))
	t.Cleanup(srv.Close)
	url := srv.URL

	t.Run("initialize", func(t *testing.T) {
		var init struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		}
		callResult(t, url, 1, "initialize", map[string]any{
			"protocolVersion": "2025-11-25",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "ainsel-plugin-github-test", "version": "0.1.0"},
		}, &init)

		// The server identity is the plugin id — the same string the manifest
		// carries and the hub prefixes tool names with.
		if init.ServerInfo.Name != "github" {
			t.Errorf("serverInfo.name = %q, want %q", init.ServerInfo.Name, "github")
		}
		if init.ServerInfo.Version != "0.1.0" {
			t.Errorf("serverInfo.version = %q, want %q", init.ServerInfo.Version, "0.1.0")
		}
		if init.ProtocolVersion == "" {
			t.Error("protocolVersion is empty, want a negotiated version")
		}
	})

	t.Run("tools/list lists every tool to a callerless request", func(t *testing.T) {
		var listed struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		callResult(t, url, 2, "tools/list", map[string]any{}, &listed)

		// Every tool is listed to every caller — filtering here would hand the
		// hub an empty list, because the hub's lister arrives with the plugin's
		// own credential and no caller context at all.
		got := make([]string, 0, len(listed.Tools))
		for _, tl := range listed.Tools {
			got = append(got, tl.Name)
		}
		slices.Sort(got)
		want := slices.Clone(wantToolNames)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("tools = %v, want %v", got, want)
		}
	})
}
