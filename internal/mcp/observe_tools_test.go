// observe_tools_test.go tests the four observation tools: what list_now and
// get_invocation_work answer over the same service the work routes read, and
// what observe_get and observe_update do to the group list the whole plugin
// observes.

package mcp

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/store"
)

// observeURL serves the endpoint with the observation tools wired over the
// fixture hub and a fresh store, and hands back the URL alongside the store the
// tools save through.
func observeURL(t *testing.T, agents []hub.Ref) (string, *store.Store) {
	t.Helper()

	st := workStore(t)
	h := &hub.Fake{SeedRuns: fixtureRuns(), Agents: agents}
	svc := api.NewWorkService(h, nil, forge.Target{Kind: forge.TargetEnterprise, Host: "ghe.example.test"}, st)
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{
		Work:    svc,
		Observe: api.NewObserveService(st, h),
	}))
	t.Cleanup(srv.Close)
	return srv.URL, st
}

// TestListNowOverMCP: the runs still going in the observed groups, answered by
// the same service the GET /api/now route answers with. The group is seeded
// first: nothing is observed until a save says so.
func TestListNowOverMCP(t *testing.T) {
	url, st := observeURL(t, observedAgents())
	if err := st.SetObservedGroups(t.Context(), []string{observedGroup}); err != nil {
		t.Fatalf("seed the groups: %v", err)
	}

	text := workText(t, url, "list_now", nil)
	var out struct {
		Runs []struct {
			ID        string `json:"id"`
			Agent     string `json:"agent"`
			AgentName string `json:"agentName"`
			Role      string `json:"role"`
			Status    string `json:"status"`
			URL       string `json:"url"`
			Subject   struct {
				Repo   string `json:"repo"`
				Number int    `json:"number"`
			} `json:"subject"`
		} `json:"runs"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode list_now: %v (%s)", err, text)
	}
	if out.Reason != "" {
		t.Errorf("reason = %q, want none when the groups are observed", out.Reason)
	}
	var running bool
	for _, r := range out.Runs {
		if r.Status == "running" {
			running = true
			if r.Role != "reviewer" {
				t.Errorf("running run %s has role %q, want the name's role", r.ID, r.Role)
			}
			if r.AgentName != "apps-reviewer" {
				t.Errorf("running run %s has agentName %q, want the display name", r.ID, r.AgentName)
			}
		}
		if r.Agent == foreignAgentID {
			t.Errorf("list_now carries a run of an agent in no observed group: %s", r.ID)
		}
	}
	if !running {
		t.Errorf("list_now = %s, want the running run among the runs", text)
	}
}

// TestListNowWithoutGroupsCarriesTheReason: the additive reason of the empty
// answer, the same one the route gives.
func TestListNowWithoutGroupsCarriesTheReason(t *testing.T) {
	url, _ := observeURL(t, observedAgents())
	text := workText(t, url, "list_now", nil)
	if !strings.Contains(text, `"runs":[]`) || !strings.Contains(text, "no groups are observed yet") {
		t.Errorf("list_now with no groups = %s, want the empty runs and the reason", text)
	}
}

// TestGetInvocationWorkOverMCP: the item a run belongs to, and what the runs
// around it cost — the same service call GET /api/invocations/{id}/work makes.
func TestGetInvocationWorkOverMCP(t *testing.T) {
	url, st := observeURL(t, observedAgents())
	if err := st.SetObservedGroups(t.Context(), []string{observedGroup}); err != nil {
		t.Fatalf("seed the groups: %v", err)
	}

	text := workText(t, url, "get_invocation_work", map[string]any{"id": "inv-2"})
	if !strings.Contains(text, `"number":34`) {
		t.Errorf("get_invocation_work = %s, want the pull request the run is about", text)
	}
	if !strings.Contains(text, `"agentName":"apps-developer"`) {
		t.Errorf("get_invocation_work = %s, want the run's display name", text)
	}

	// A run of no observed agent is "not found", not an error about the hub.
	if _, isErr := callTool(t, workRequest(), url, 2, "get_invocation_work", map[string]any{"id": foreignAgentID}); !isErr {
		t.Errorf("get_invocation_work of a foreign run answered without an error")
	}
	if _, isErr := callTool(t, workRequest(), url, 3, "get_invocation_work", nil); !isErr {
		t.Errorf("get_invocation_work without an id answered without an error")
	}
}

// TestObserveRoundTripOverMCP: observe_update saves the list and answers with
// the warnings; observe_get reads it back. The unknown name is stored, and the
// warning names it — a save the caller can act on, not a refusal.
func TestObserveRoundTripOverMCP(t *testing.T) {
	url, st := observeURL(t, observedAgents())

	text, isErr := callTool(t, adminHeaders(t), url, 1, "observe_update", map[string]any{
		"groups": []any{observedGroup, "g-no-agents"},
	})
	if isErr {
		t.Fatalf("observe_update: %s", text)
	}
	var out api.ObserveAnswer
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode observe_update: %v (%s)", err, text)
	}
	if len(out.Groups) != 2 {
		t.Errorf("groups = %q, want both saved", out.Groups)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "g-no-agents") {
		t.Errorf("warnings = %q, want the group without agents named", out.Warnings)
	}
	stored, err := st.ObservedGroups(t.Context())
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if len(stored) != 2 {
		t.Errorf("stored = %q, want both", stored)
	}

	text, isErr = callTool(t, adminHeaders(t), url, 2, "observe_get", nil)
	if isErr {
		t.Fatalf("observe_get: %s", text)
	}
	out = api.ObserveAnswer{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode observe_get: %v (%s)", err, text)
	}
	if len(out.Groups) != 2 {
		t.Errorf("observe_get = %q, want the stored list back", out.Groups)
	}
}

// TestObserveUpdateRequiresAdmin: the save is the admin's alone, behind the
// gate the setup and settings tools run; nothing is stored for a refusal.
func TestObserveUpdateRequiresAdmin(t *testing.T) {
	url, st := observeURL(t, observedAgents())

	if _, isErr := callTool(t, setupHeaders(t, false, nil), url, 1, "observe_update", map[string]any{"groups": []any{"g-x"}}); !isErr {
		t.Errorf("observe_update as a non-admin answered without an error")
	}
	if _, isErr := callTool(t, userHeaders(t), url, 2, "observe_update", map[string]any{"groups": []any{"g-x"}}); !isErr {
		t.Errorf("observe_update as a plain user answered without an error")
	}
	stored, err := st.ObservedGroups(t.Context())
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if len(stored) != 0 {
		t.Errorf("a refused save stored %q", stored)
	}
}

// TestObserveToolsUnwired: without an observation service the tools are still
// listed and say so when called.
func TestObserveToolsUnwired(t *testing.T) {
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{}))
	t.Cleanup(srv.Close)
	if text, isErr := callTool(t, adminHeaders(t), srv.URL, 1, "observe_get", nil); !isErr || !strings.Contains(text, "not configured") {
		t.Errorf("observe_get unwired = %q (error %v)", text, isErr)
	}
}
