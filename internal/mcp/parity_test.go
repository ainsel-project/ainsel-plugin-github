// parity_test.go is the rule the whole endpoint is built under: every API
// route has an MCP tool, and Routes() is the one source both sides are checked
// against. A route added without a tool, or a route removed while its tool
// stays, fails here — the console and the hub's clients cannot drift apart in
// silence.

package mcp

import (
	"testing"

	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
)

// routeTools is the route->tool mapping the rule states: each of the API's own
// routes with the tool that answers the same question through the same service
// method. The key is the method and the path pattern, exactly as Routes()
// spells them.
var routeTools = map[string]string{
	"GET /api/now":                          "list_now",
	"GET /api/work":                         "list_work",
	"GET /api/work/{owner}/{repo}/{number}": "get_work_item",
	"GET /api/invocations/{id}/work":        "get_invocation_work",
	"GET /api/observe":                      "observe_get",
	"PUT /api/observe":                      "observe_update",
}

// TestEveryRouteHasAnMCPTool walks Routes() — the one source the API mux is
// registered from — and checks each route against the tool set: a route of its
// own must name a tool here, and the tool must be one the endpoint lists.
func TestEveryRouteHasAnMCPTool(t *testing.T) {
	listed := map[string]bool{}
	for _, name := range wantToolNames {
		listed[name] = true
	}

	for _, route := range api.Routes(nil, nil) {
		tool, ok := routeTools[route.Pattern]
		if !ok {
			t.Errorf("route %s has no MCP tool: add one to routeTools and register it", route.Pattern)
			continue
		}
		if !listed[tool] {
			t.Errorf("route %s names tool %q, which the endpoint does not list", route.Pattern, tool)
		}
	}

	// The mapping names no route that is not there, so a renamed route cannot
	// leave a dead entry pretending to be covered.
	present := map[string]bool{}
	for _, route := range api.Routes(nil, nil) {
		present[route.Pattern] = true
	}
	for pattern, tool := range routeTools {
		if !present[pattern] {
			t.Errorf("routeTools names %s (tool %q), which Routes() does not list", pattern, tool)
		}
	}
}
