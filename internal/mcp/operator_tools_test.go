// operator_tools_test.go tests the read-only work tools: what list_work answers
// with, how it narrows, and what it says when it cannot answer. The tools touch no
// GitHub — they read the hub's record of runs back through the same WorkService the
// API routes use — so the world here is a fake hub with seeded runs and an install
// that says which connectors are this plugin's work.

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/store"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

// The GitHub the service links to and the two repositories its install has worked
// on. Expected URLs are written out in full from these rather than rebuilt with the
// helpers that produce them, so a change to the URL shape fails here.
const (
	workWeb   = "https://ghe.example.test"
	appsRepo  = "acme/apps"
	otherRepo = "acme/other"

	// workCred is the credential the hub is imagined to have forwarded with the
	// call; TestListWorkCarriesTheCallersCredential asserts it is the credential
	// the hub is called back with.
	workCred = "ainselp_workcaller"

	// The three role agents of the fixture: their display names spell the role.
	refinerAgentID  = "a-dd63ebe8"
	devAgentID      = "a-b626d516"
	reviewerAgentID = "a-5950e4c3"

	refinerConnector  = "c-db61bbdd"
	devConnector      = "c-2cfb8617"
	reviewerConnector = "c-e01e6f36"

	// foreignConnector is a connector no install of this plugin points at, and so
	// the run on it is not this plugin's work.
	foreignConnector = "c-00000000"

	// observedGroup is the one group the fixtures observe. The read path asks the
	// hub for the agents of the observed groups alone: the three role agents of
	// the fixture install and nobody else.
	observedGroup = "g-observed"

	// foreignAgentID is the agent behind the run no answer may contain: it lives in
	// a group nobody observes.
	foreignAgentID = "a-foreign"
)

// observedAgents is the agent list the fake hub answers with for the caller: the
// three role agents of the observed group, their display names spelling the role,
// and one agent in a group nobody observes.
func observedAgents() []hub.Ref {
	return []hub.Ref{
		{ID: refinerAgentID, Name: "apps-refiner", GroupName: observedGroup},
		{ID: devAgentID, Name: "apps-developer", GroupName: observedGroup},
		{ID: reviewerAgentID, Name: "apps-reviewer", GroupName: observedGroup},
		{ID: foreignAgentID, Name: "foreign-bot", GroupName: "g-elsewhere"},
	}
}

// day is the date most of the fixture runs hang off — two days back, so every one
// of them is inside the default 30-day window and inside the seven days AInsel's
// token metrics reach, which is why the priced ones below may honestly carry a
// cost. A distance back from now rather than a calendar date: the fake hub filters
// by since, and a fixed date stops being answerable for once the window passes it.
var day = time.Now().UTC().Add(-2 * 24 * time.Hour).Truncate(24 * time.Hour)

// oldDay is a run's day beyond that seven-day metrics window: a finished run there
// has a cost nobody can still measure, which is what makes its cost unknown rather
// than zero (ruling C6).
var oldDay = time.Now().UTC().Add(-8 * 24 * time.Hour).Truncate(24 * time.Hour)

// on is a run time on a given day: on(day, 9, 30) is 09:30 UTC of that day.
func on(when time.Time, hour, minute int) time.Time {
	return when.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

// ending spells a finished run's end time as the *time.Time the type carries.
func ending(t time.Time) *time.Time { return &t }

// issueOf is the subject of a run about an issue in the named repository.
func issueOf(repo string, number int, title string) forge.Subject {
	return forge.Subject{Repo: repo, Number: number, Kind: forge.KindIssue, Title: title}
}

// pullOf is the subject of a run about a pull request, carrying the title and branch
// the linking rule reads: this one names issue 12 in its scope and in its branch.
func pullOf(repo string, number int, title, branch string) forge.Subject {
	return forge.Subject{Repo: repo, Number: number, Kind: forge.KindPull, Title: title, Branch: branch}
}

// fixtureRuns are the runs the hub answers with: two on issue #12 and the pull
// request that closes it — one of those still running and unpriced — one queued on
// another repository, one finished so far back that its cost was never measured,
// and one on a connector no install points at, which is the run no answer below
// may contain.
func fixtureRuns() []work.Run {
	return []work.Run{
		{
			ID: "inv-1", Agent: refinerAgentID, Status: "success", Connector: refinerConnector,
			Start: on(day, 9, 0), End: ending(on(day, 9, 30)), CostUSD: 0.25, CostKnown: true,
			Subject: issueOf(appsRepo, 12, "Search the word list"),
		},
		{
			ID: "inv-2", Agent: devAgentID, Status: "success", Connector: devConnector,
			Start: on(day, 10, 0), End: ending(on(day, 11, 0)), CostUSD: 1.5, CostKnown: true,
			Subject: pullOf(appsRepo, 34, "feat(#12): search the word list", "feat/12-word-list"),
		},
		{
			// Still running: nothing has priced it, so the pull's total is unknown
			// rather than the 1.5 of the run that finished.
			ID: "inv-3", Agent: reviewerAgentID, Status: "running", Connector: reviewerConnector,
			Start:   on(day, 12, 0),
			Subject: pullOf(appsRepo, 34, "feat(#12): search the word list", "feat/12-word-list"),
		},
		{
			ID: "inv-4", Agent: refinerAgentID, Status: "queued", Connector: refinerConnector,
			Start:   on(day, 14, 0),
			Subject: issueOf(otherRepo, 3, "Ship it"),
		},
		{
			// Eight days old: past the window AInsel's token metrics reach back,
			// so this finished run has a duration and no cost (ruling C6).
			ID: "inv-5", Agent: devAgentID, Status: "success", Connector: devConnector,
			Start: on(oldDay, 10, 0), End: ending(on(oldDay, 10, 20)),
			Subject: issueOf(appsRepo, 51, "Archive the old runs"),
		},
		{
			// Another install's agent: in no observed group, so not this plugin's work.
			ID: "inv-6", Agent: foreignAgentID, Status: "success", Connector: foreignConnector,
			Start: on(day, 15, 0), End: ending(on(day, 15, 5)), CostUSD: 9, CostKnown: true,
			Subject: issueOf("someone/else", 7, "Not ours"),
		},
	}
}

// spyWork is the fake hub with the answers a hub.Fake cannot give: the credential
// and the agent list a Runs call was made with, and a failure to hand back.
type spyWork struct {
	*hub.Fake

	// credential is the caller's credential the last Runs call carried, "" when it
	// carried none. A hub call without one is a call the real hub would refuse, so
	// the tool asserts that the credential it was handed is the one it passes on.
	credential string

	// agents is the agent list the last Runs call was asked for: the ids of the
	// observed groups' agents, the only work the read path counts as its own.
	agents []string

	// err is what Runs returns instead of the seed — the hub saying no.
	err error
}

var _ hub.Client = (*spyWork)(nil)

func (c *spyWork) Runs(ctx context.Context, q hub.RunsQuery) ([]work.Run, error) {
	c.credential, _ = hub.CredentialFromContext(ctx)
	c.agents = append([]string(nil), q.Agents...)
	if c.err != nil {
		return nil, c.err
	}
	return c.Fake.Runs(ctx, q)
}

// workStore opens a real store in a temporary directory.
func workStore(t *testing.T) *store.Store {
	t.Helper()

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	return st
}

// operatorService builds the read path the work tools are mounted on: the fixture
// hub, the event-subject cache, the fixture GitHub every link is built from, and
// the one observed group.
func operatorService(t *testing.T, client hub.Client) *api.WorkService {
	t.Helper()
	return api.NewWorkService(client, workStore(t),
		forge.Target{Kind: forge.TargetEnterprise, Host: strings.TrimPrefix(workWeb, "https://")},
		staticWorkGroups{observedGroup})
}

// staticWorkGroups is an api.GroupSource with a fixed answer: the groups it was
// built with, every time.
type staticWorkGroups []string

func (g staticWorkGroups) ObservedGroups(context.Context) ([]string, error) { return g, nil }

// servedWork starts the endpoint over a freshly seeded fake hub and hands back its
// URL alongside the spy, for the assertions about what the tools asked the hub.
func servedWork(t *testing.T) (string, *spyWork) {
	t.Helper()

	spy := &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}}
	return servedWorkOver(t, spy), spy
}

// servedWorkOver starts the same endpoint over a hub of the test's own — the one
// that answers a failure, or the one there is no hub behind at all.
func servedWorkOver(t *testing.T, client hub.Client) string {
	t.Helper()

	srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, client)}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// workRequest is the header a hub-proxied tool call arrives with: the credential the
// hub minted for the caller behind it, and the invocation the call belongs to.
func workRequest() http.Header {
	return http.Header{
		"X-Ainsel-Credential":    {workCred},
		"X-Ainsel-Invocation-Id": {"inv-tool-1"},
	}
}

// workText calls a tool and fails the test if the tool said it failed.
func workText(t *testing.T, url, tool string, args map[string]any) string {
	t.Helper()

	text, isErr := callTool(t, workRequest(), url, 30, tool, args)
	if isErr {
		t.Fatalf("tools/call %s: tool failed: %s", tool, text)
	}
	return text
}

// decodeJSON reads a tool's answer as the shape given.
func decodeJSON[T any](t *testing.T, text string) T {
	t.Helper()

	var v T
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("decode tool answer %q: %v", text, err)
	}
	return v
}

// listedItem is one entry of list_work's answer, and of the pulls nested in it.
type listedItem struct {
	Repo         string       `json:"repo"`
	Number       int          `json:"number"`
	Kind         string       `json:"kind"`
	Title        string       `json:"title"`
	URL          string       `json:"url"`
	CostUSD      *float64     `json:"costUsd"`
	DurationMs   int64        `json:"durationMs"`
	Runs         int          `json:"runs"`
	LastActivity string       `json:"lastActivity"`
	PRs          []listedItem `json:"prs"`
}

// workList is list_work's whole answer.
type workList struct {
	Items []listedItem `json:"items"`
}

// listedTool is one tools/list entry read as far as these tests check it: what a
// caller is told about a tool before it calls anything — the arguments it must give,
// and the four hints that say what kind of call this is.
type listedTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema struct {
		Type       string         `json:"type"`
		Required   []string       `json:"required"`
		Properties map[string]any `json:"properties"`
	} `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint    *bool `json:"readOnlyHint"`
		DestructiveHint *bool `json:"destructiveHint"`
		IdempotentHint  *bool `json:"idempotentHint"`
		OpenWorldHint   *bool `json:"openWorldHint"`
	} `json:"annotations"`
}

// listedByName indexes a tools/list answer by tool name.
func listedByName(tools []listedTool) map[string]listedTool {
	byName := make(map[string]listedTool, len(tools))
	for _, tool := range tools {
		byName[tool.Name] = tool
	}
	return byName
}

// assertReadOnlyWorkHints states what both work tools promise about themselves: they
// read the hub's record of runs, write nothing, answer the same way to the same
// arguments, and never contact GitHub — a hint left unstated reads to a client as the
// worst case, an absent readOnlyHint as "this tool may destroy something".
func assertReadOnlyWorkHints(t *testing.T, name string, tool listedTool) {
	t.Helper()

	if tool.Annotations.ReadOnlyHint == nil || !*tool.Annotations.ReadOnlyHint {
		t.Errorf("%s: readOnlyHint is not true", name)
	}
	if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
		t.Errorf("%s: destructiveHint is not false", name)
	}
	if tool.Annotations.IdempotentHint == nil || !*tool.Annotations.IdempotentHint {
		t.Errorf("%s: idempotentHint is not true", name)
	}
	// Closed world, unlike the agent tools: these read the hub's record of runs
	// and never ask GitHub anything.
	if tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
		t.Errorf("%s: openWorldHint is not false", name)
	}
}

// workDetail is get_work_item's answer: the same identity as a listedItem, but with
// the runs themselves rather than a count of them, and the nested pulls left compact.
type workDetail struct {
	Repo       string       `json:"repo"`
	Number     int          `json:"number"`
	Kind       string       `json:"kind"`
	Title      string       `json:"title"`
	URL        string       `json:"url"`
	CostUSD    *float64     `json:"costUsd"`
	DurationMs int64        `json:"durationMs"`
	Runs       []detailRun  `json:"runs"`
	PRs        []listedItem `json:"prs"`
}

// detailRun is one run of a thread: who ran it, in which role, how it ended, and what
// it cost — null when nobody measured.
type detailRun struct {
	ID        string   `json:"id"`
	Agent     string   `json:"agent"`
	AgentName string   `json:"agentName"`
	Role      string   `json:"role"`
	Status    string   `json:"status"`
	Start     string   `json:"start"`
	End       *string  `json:"end"`
	CostUSD   *float64 `json:"costUsd"`
}

// found returns the entry for one repository's number — a top-level thread or a pull
// nested in one — or nil.
func (l workList) found(repo string, number int) *listedItem {
	for i, it := range l.Items {
		if it.Repo == repo && it.Number == number {
			return &l.Items[i]
		}
		for j, pr := range it.PRs {
			if pr.Repo == repo && pr.Number == number {
				return &l.Items[i].PRs[j]
			}
		}
	}
	return nil
}

// TestListWorkIsListedWithItsArguments is the hub's side of the contract for the one
// work tool: it arrives with the plugin's own credential and no caller at all, and
// what it gets is the tool with its arguments and its read-only hints stated — a
// hint left unstated reads to a client as the worst case, an absent
// readOnlyHint as "this tool may destroy something".
func TestListWorkIsListedWithItsArguments(t *testing.T) {
	spy := &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}}
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, spy)}))
	t.Cleanup(srv.Close)

	var listed struct {
		Tools []listedTool `json:"tools"`
	}
	callResult(t, srv.URL, 31, "tools/list", map[string]any{}, &listed)

	tool, ok := listedByName(listed.Tools)["list_work"]
	if !ok {
		t.Fatalf("no list_work in %+v", listed.Tools)
	}
	assertReadOnlyWorkHints(t, "list_work", tool)

	// One description serves both callers: an operator reaches this tool as
	// github_list_work and an agent as plain list_work, so naming either would
	// name the wrong one for the other.
	if strings.Contains(tool.Description, pluginName+"_") {
		t.Errorf("description names a qualified tool name: %q", tool.Description)
	}

	// Every argument narrows and none is required: a caller that names nothing
	// asks for this plugin's whole recent work, which is a legitimate question.
	if len(tool.InputSchema.Required) != 0 {
		t.Errorf("required = %v, want none", tool.InputSchema.Required)
	}
	for _, name := range []string{"repo", "agent", "since"} {
		if _, ok := tool.InputSchema.Properties[name]; !ok {
			t.Errorf("list_work has no %q argument", name)
		}
	}

	// Listing what the plugin offers is not a reason to ask the hub anything: the
	// tools are known without it.
	if slices.Contains(spy.Calls, "Runs") {
		t.Error("tools/list asked the hub for runs")
	}
}

// TestListWorkAnswersWithGitHubPages is the tool's promise: a caller that asks what
// AInsel has been working on gets the work, and the page on GitHub to read it at.
func TestListWorkAnswersWithGitHubPages(t *testing.T) {
	url, _ := servedWork(t)

	text := workText(t, url, "list_work", nil)
	got := decodeJSON[workList](t, text)

	// Three threads have runs: the issue and the repository that has only a queued
	// run, and the issue whose run is too old to have a cost.
	if len(got.Items) != 3 {
		t.Fatalf("items = %+v, want the three threads with runs", got.Items)
	}

	issue := got.found(appsRepo, 12)
	if issue == nil {
		t.Fatalf("no item for issue 12: %+v", got.Items)
	}
	if want := workWeb + "/" + appsRepo + "/issues/12"; issue.URL != want {
		t.Errorf("item URL = %q, want %q", issue.URL, want)
	}
	if issue.Kind != "issue" {
		t.Errorf("kind = %q, want issue", issue.Kind)
	}
	if issue.Title != "Search the word list" {
		t.Errorf("title = %q, want the issue's", issue.Title)
	}
	// The issue's own finished run: 30 minutes. The pull request's hour is the
	// pull's own, summed there and not here.
	if want := int64(30 * 60 * 1000); issue.DurationMs != want {
		t.Errorf("durationMs = %d, want %d", issue.DurationMs, want)
	}
	if issue.Runs != 1 {
		t.Errorf("runs = %d, want 1 (the pull request's runs are the pull's own)", issue.Runs)
	}
	if issue.CostUSD == nil || *issue.CostUSD != 0.25 {
		t.Errorf("costUsd = %v, want 0.25", issue.CostUSD)
	}
	if issue.LastActivity == "" {
		t.Error("lastActivity is empty, and a caller cannot tell when this was worked on")
	}

	// The pull request that names the issue sits under it, with its own page: the
	// thread and the code are two pages on GitHub.
	if len(issue.PRs) != 1 {
		t.Fatalf("prs = %+v, want pull 34", issue.PRs)
	}
	pull := issue.PRs[0]
	if want := workWeb + "/" + appsRepo + "/pull/34"; pull.URL != want {
		t.Errorf("nested pull URL = %q, want %q", pull.URL, want)
	}
	if pull.Kind != "pull" {
		t.Errorf("nested kind = %q, want pull", pull.Kind)
	}
	if pull.Runs != 2 {
		t.Errorf("nested runs = %d, want 2", pull.Runs)
	}

	// A run nobody priced makes the total unknown, not zero: the pull's running run
	// has no cost, so its costUsd is null in the bytes rather than a number nobody
	// measured.
	if pull.CostUSD != nil {
		t.Errorf("nested pull costUsd = %v, want null", *pull.CostUSD)
	}
	if !strings.Contains(text, `"costUsd":null`) {
		t.Error("no explicit null cost in the answer: an unknown cost must not read as a zero")
	}

	// A run older than the seven days AInsel's token metrics reach is the same
	// answer: it happened, its duration is known, its cost is not.
	old := got.found(appsRepo, 51)
	if old == nil {
		t.Fatalf("no item for issue 51: %+v", got.Items)
	}
	if old.CostUSD != nil {
		t.Errorf("issue 51 costUsd = %v, want null (older than the metrics window)", *old.CostUSD)
	}
	if want := int64(20 * 60 * 1000); old.DurationMs != want {
		t.Errorf("issue 51 durationMs = %d, want %d", old.DurationMs, want)
	}

	// Another repository's thread is in the same answer, since no repository was
	// named.
	if got.found(otherRepo, 3) == nil {
		t.Errorf("no item for %s#3: %+v", otherRepo, got.Items)
	}

	// A connector no install points at is not this plugin's work.
	if strings.Contains(workText(t, url, "list_work", nil), "someone/else") {
		t.Error("the answer contains a repository on a GitHub this plugin was never installed on")
	}
}

// TestListWorkAsksOnlyTheObservedGroupsAgents pins where the boundary of "our work"
// is drawn: the read asks the hub for the agents of the observed groups alone, so a
// run on an agent in no observed group is nobody's to answer with.
func TestListWorkAsksOnlyTheObservedGroupsAgents(t *testing.T) {
	url, spy := servedWork(t)

	workText(t, url, "list_work", nil)

	want := []string{refinerAgentID, devAgentID, reviewerAgentID}
	if !slices.Equal(spy.agents, want) {
		t.Errorf("hub was asked for agents %v, want %v", spy.agents, want)
	}
}

// TestListWorkNarrowsToWhatWasNamed checks the three filters: a repository, an agent
// and how far back. Each narrows the work rather than the answer, so what is left is
// still a thread rather than a run log.
func TestListWorkNarrowsToWhatWasNamed(t *testing.T) {
	url, _ := servedWork(t)

	t.Run("repo", func(t *testing.T) {
		got := decodeJSON[workList](t, workText(t, url, "list_work", map[string]any{"repo": appsRepo}))
		if len(got.Items) != 2 {
			t.Fatalf("items = %+v, want only %s's two threads", got.Items, appsRepo)
		}
		for _, it := range got.Items {
			if it.Repo != appsRepo {
				t.Errorf("item %+v belongs to another repository", it)
			}
		}
		issue := got.found(appsRepo, 12)
		if issue == nil || len(issue.PRs) != 1 {
			t.Errorf("nested pulls = %+v, want the pull the issue still holds", issue)
		}
	})

	t.Run("agent", func(t *testing.T) {
		// The agent's id, not its display name (ruling C3): the id is what a run
		// carries and what the install maps to a role.
		got := decodeJSON[workList](t, workText(t, url, "list_work", map[string]any{"agent": devAgentID}))
		// The developer ran the pull request, which stays nested under the issue it
		// closes even though no run of the refiner's is in the answer: what may not
		// appear is a thread of another agent's.
		for _, it := range got.Items {
			if it.Repo == otherRepo {
				t.Errorf("item %+v belongs to another agent", it)
			}
		}
		if got.found(appsRepo, 34) == nil {
			t.Error("the developer's pull request is missing from its own agent's work")
		}
		if got.found(appsRepo, 51) == nil {
			t.Error("the developer's older issue is missing from its own agent's work")
		}
		if got.found(otherRepo, 3) != nil {
			t.Error("the refiner's queued thread appears in the developer's work")
		}
	})

	t.Run("since", func(t *testing.T) {
		// Six days stops short of the eight-day-old run: the thread it is the only
		// run of leaves the answer, and the rest stays whole.
		got := decodeJSON[workList](t, workText(t, url, "list_work", map[string]any{"since": "6d"}))
		if got.found(appsRepo, 51) != nil {
			t.Errorf("issue 51 is inside a 6-day window: %+v", got.Items)
		}
		if len(got.Items) != 2 {
			t.Errorf("items = %+v, want the two threads of the fixture day", got.Items)
		}

		// The same window spelled as a moment, answering for everything since.
		all := decodeJSON[workList](t, workText(t, url, "list_work", map[string]any{
			"since": oldDay.Add(-time.Hour).Format(time.RFC3339),
		}))
		if len(all.Items) != 3 {
			t.Errorf("items = %+v, want all three threads inside a window that covers the older day", all.Items)
		}
	})

	t.Run("since that is no window", func(t *testing.T) {
		text, isErr := callTool(t, workRequest(), url, 32, "list_work", map[string]any{"since": "last tuesday"})
		if !isErr || !strings.Contains(text, "since") {
			t.Errorf("answer = %q (isError %v), want a tool error naming since", text, isErr)
		}
	})

	t.Run("repo that has no work", func(t *testing.T) {
		got := decodeJSON[workList](t, workText(t, url, "list_work", map[string]any{"repo": "nobody/nothing"}))
		if len(got.Items) != 0 {
			t.Errorf("items = %+v, want none", got.Items)
		}
	})
}

// TestListWorkAnswersForAnyCallerWithACredential is what "both" in the manifest
// means at the tool: an operator's call and an agent's call are both answered, and
// neither is answered from the plugin's own identity.
func TestListWorkAnswersForAnyCallerWithACredential(t *testing.T) {
	for _, tt := range []struct {
		name   string
		header http.Header
	}{
		{name: "operator's call", header: userHeaders(t)},
		{name: "agent's call", header: agentHeaders()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			spy := &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}}
			srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, spy)}))
			t.Cleanup(srv.Close)

			text, isErr := callTool(t, tt.header, srv.URL, 33, "list_work", nil)
			if isErr {
				t.Fatalf("list_work failed for a caller: %s", text)
			}
			if got := decodeJSON[workList](t, text); len(got.Items) == 0 {
				t.Error("the answer is empty, and a caller who was shown no work cannot tell that from none")
			}
		})
	}
}

// TestListWorkWithoutCredentialIsRefused is ruling C5 at the tool's door: a call the
// hub forwarded with no credential is refused rather than answered from the plugin's
// own identity, which sees every install.
func TestListWorkWithoutCredentialIsRefused(t *testing.T) {
	spy := &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}}
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, spy)}))
	t.Cleanup(srv.Close)

	h := http.Header{}
	h.Set("X-Ainsel-Invocation-Id", "inv-tool-1")
	text, isErr := callTool(t, h, srv.URL, 34, "list_work", map[string]any{"repo": appsRepo})
	if !isErr || text != "missing credential" {
		t.Errorf("answer = %q (isError %v), want the tool error \"missing credential\"", text, isErr)
	}

	// And nothing was asked of the hub on the way: the refusal is the whole call.
	if slices.Contains(spy.Calls, "Runs") {
		t.Error("a call with no credential still read the hub")
	}
}

// TestListWorkCarriesTheCallersCredential checks the other half of the rule: the
// credential the hub forwarded is the one the hub is called back with, so what comes
// back is what that caller may see and no more.
func TestListWorkCarriesTheCallersCredential(t *testing.T) {
	url, spy := servedWork(t)

	workText(t, url, "list_work", map[string]any{"repo": appsRepo})
	if spy.credential != workCred {
		t.Errorf("hub was called with credential %q, want the forwarded one", spy.credential)
	}
}

// TestListWorkFailureSaysWhatFailed is the difference between a hub that said no and
// a hub that did not answer: a caller who is not allowed to see the work is told so,
// and a caller whose work is unreachable is not told that about themselves.
func TestListWorkFailureSaysWhatFailed(t *testing.T) {
	tests := []struct {
		name   string
		client hub.Client
		want   string
	}{
		{name: "hub says no", client: &spyWork{Fake: &hub.Fake{Agents: observedAgents()}, err: &hub.StatusError{Code: http.StatusForbidden}}, want: "forbidden"},
		{name: "hub is down", client: &spyWork{Fake: &hub.Fake{Agents: observedAgents()}, err: errors.New("connection refused")}, want: "hub unavailable"},
		{name: "no hub at all", client: nil, want: "hub not configured"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := servedWorkOver(t, tt.client)

			text, isErr := callTool(t, workRequest(), url, 35, "list_work", map[string]any{"repo": appsRepo})
			if !isErr || text != tt.want {
				t.Errorf("answer = %q (isError %v), want the tool error %q", text, isErr, tt.want)
			}
		})
	}

	// The same wording for a plugin whose work read path was never wired: nothing
	// was configured to answer with, which is what "hub not configured" says.
	t.Run("no read path wired", func(t *testing.T) {
		srv := httptest.NewServer(NewHandler("0.1.0", Deps{}))
		t.Cleanup(srv.Close)

		text, isErr := callTool(t, workRequest(), srv.URL, 36, "list_work", nil)
		if !isErr || text != "hub not configured" {
			t.Errorf("answer = %q (isError %v), want the tool error \"hub not configured\"", text, isErr)
		}
	})
}

// -- get_work_item ---------------------------------------------------------------------

// TestGetWorkItemIsListedWithItsArguments is the hub's side of the contract for the
// second work tool. Unlike list_work, both of its arguments are required: a caller that
// names nothing is told to name something rather than handed every thread the plugin can
// see, which is the question list_work is for.
func TestGetWorkItemIsListedWithItsArguments(t *testing.T) {
	spy := &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}}
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, spy)}))
	t.Cleanup(srv.Close)

	var listed struct {
		Tools []listedTool `json:"tools"`
	}
	callResult(t, srv.URL, 40, "tools/list", map[string]any{}, &listed)

	tool, ok := listedByName(listed.Tools)["get_work_item"]
	if !ok {
		t.Fatalf("no get_work_item in %+v", listed.Tools)
	}
	assertReadOnlyWorkHints(t, "get_work_item", tool)

	// The same one description for both callers as list_work: an operator reaches this
	// tool as github_get_work_item and an agent as plain get_work_item.
	if strings.Contains(tool.Description, pluginName+"_") {
		t.Errorf("description names a qualified tool name: %q", tool.Description)
	}

	required := slices.Clone(tool.InputSchema.Required)
	slices.Sort(required)
	if !slices.Equal(required, []string{"number", "repo"}) {
		t.Errorf("required = %v, want repo and number", tool.InputSchema.Required)
	}
	for _, name := range []string{"repo", "number"} {
		if _, ok := tool.InputSchema.Properties[name]; !ok {
			t.Errorf("get_work_item has no %q argument", name)
		}
	}

	// Listing what the plugin offers is not a reason to ask the hub anything.
	if slices.Contains(spy.Calls, "Runs") {
		t.Error("tools/list asked the hub for runs")
	}
}

// TestGetWorkItemAnswersWithItsRuns is the second tool's promise: the one thread a caller
// names, its runs spelled out one by one rather than counted, and the page on GitHub to
// read it at.
func TestGetWorkItemAnswersWithItsRuns(t *testing.T) {
	url, _ := servedWork(t)

	text := workText(t, url, "get_work_item", map[string]any{"repo": appsRepo, "number": 12})
	got := decodeJSON[workDetail](t, text)

	if got.Repo != appsRepo || got.Number != 12 {
		t.Errorf("subject = %s #%d, want %s #12", got.Repo, got.Number, appsRepo)
	}
	if got.Kind != "issue" {
		t.Errorf("kind = %q, want issue", got.Kind)
	}
	if got.Title != "Search the word list" {
		t.Errorf("title = %q, want the issue's", got.Title)
	}
	if want := workWeb + "/" + appsRepo + "/issues/12"; got.URL != want {
		t.Errorf("URL = %q, want %q", got.URL, want)
	}
	// The thread's own finished runs, and what they cost: the nested pull's hour is the
	// pull's own and is not summed in here.
	if want := int64(30 * 60 * 1000); got.DurationMs != want {
		t.Errorf("durationMs = %d, want %d", got.DurationMs, want)
	}
	if got.CostUSD == nil || *got.CostUSD != 0.25 {
		t.Errorf("costUsd = %v, want 0.25", got.CostUSD)
	}

	if len(got.Runs) != 1 {
		t.Fatalf("runs = %+v, want the issue's one run", got.Runs)
	}
	run := got.Runs[0]
	if run.ID != "inv-1" || run.Agent != refinerAgentID || run.Role != "refiner" || run.Status != "success" {
		t.Errorf("run = %+v, want the refiner's successful inv-1", run)
	}
	if run.AgentName != "apps-refiner" {
		t.Errorf("run agentName = %q, want the display name", run.AgentName)
	}
	if want := on(day, 9, 0).Format(time.RFC3339); run.Start != want {
		t.Errorf("run start = %q, want %q", run.Start, want)
	}
	if run.End == nil || *run.End != on(day, 9, 30).Format(time.RFC3339) {
		t.Errorf("run end = %v, want the run's finished moment", run.End)
	}
	if run.CostUSD == nil || *run.CostUSD != 0.25 {
		t.Errorf("run costUsd = %v, want 0.25", run.CostUSD)
	}

	// The pull request the list nests under this issue is named here but not expanded:
	// the caller asked about one thread, and the answer is that thread with its runs.
	if len(got.PRs) != 1 || got.PRs[0].Number != 34 {
		t.Fatalf("prs = %+v, want pull 34", got.PRs)
	}
	if got.PRs[0].Runs != 2 {
		t.Errorf("nested pull runs = %d, want the count 2 (get_work_item expands one thread)", got.PRs[0].Runs)
	}
}

// TestGetWorkItemReadsANestedPullByItsOwnNumber covers why the lookup searches nested
// pulls and not only the top level: a caller that only knows the pull's number reads the
// pull directly, and gets the pull's own runs rather than the issue's.
func TestGetWorkItemReadsANestedPullByItsOwnNumber(t *testing.T) {
	url, _ := servedWork(t)

	text := workText(t, url, "get_work_item", map[string]any{"repo": appsRepo, "number": 34})
	got := decodeJSON[workDetail](t, text)

	if got.Kind != "pull" {
		t.Errorf("kind = %q, want pull", got.Kind)
	}
	if want := workWeb + "/" + appsRepo + "/pull/34"; got.URL != want {
		t.Errorf("URL = %q, want %q", got.URL, want)
	}
	if len(got.Runs) != 2 {
		t.Fatalf("runs = %+v, want the pull's two", got.Runs)
	}
	// Nothing nests under a pull request: a link names an issue, so a pull is never
	// filed under another one.
	if len(got.PRs) != 0 {
		t.Errorf("prs = %+v, want none", got.PRs)
	}

	// The thread's total is unknown because one of its runs is still going: null at the
	// top as well as on the run nobody priced.
	if got.CostUSD != nil {
		t.Errorf("costUsd = %v, want null (a running run has no cost yet)", *got.CostUSD)
	}
	if !strings.Contains(text, `"costUsd":null`) {
		t.Error("no explicit null cost in the answer: an unknown cost must not read as a zero")
	}
	for _, r := range got.Runs {
		if r.ID == "inv-3" && r.CostUSD != nil {
			t.Errorf("unpriced run %q costUsd = %v, want null", r.ID, *r.CostUSD)
		}
		if r.ID == "inv-3" && r.End != nil {
			t.Errorf("running run %q has end %v, want none", r.ID, *r.End)
		}
	}
}

// TestGetWorkItemCostOutsideTheMetricsWindowIsNull is ruling C6 at this tool: a run older
// than the seven days AInsel's token metrics reach back has a duration and no price, and
// both the run and the thread it is the only run of read as unpriced rather than as free.
func TestGetWorkItemCostOutsideTheMetricsWindowIsNull(t *testing.T) {
	url, _ := servedWork(t)

	text := workText(t, url, "get_work_item", map[string]any{"repo": appsRepo, "number": 51})
	got := decodeJSON[workDetail](t, text)

	if got.CostUSD != nil {
		t.Errorf("costUsd = %v, want null (older than the metrics window)", *got.CostUSD)
	}
	if len(got.Runs) != 1 || got.Runs[0].CostUSD != nil {
		t.Fatalf("runs = %+v, want the one unpriced run", got.Runs)
	}
	// The duration is still known: what is missing is the price, not the run.
	if want := int64(20 * 60 * 1000); got.DurationMs != want {
		t.Errorf("durationMs = %d, want %d", got.DurationMs, want)
	}
	if !strings.Contains(text, `"costUsd":null`) {
		t.Error("no explicit null cost in the answer: an unknown cost must not read as a zero")
	}
}

// TestGetWorkItemRefusesWhatItCannotLookUp covers the two ways a caller asks wrongly: an
// argument missing or unusable — each refusal naming the argument it is about — and a
// thread with no work behind it, which is an answer rather than a mistake.
func TestGetWorkItemRefusesWhatItCannotLookUp(t *testing.T) {
	url, _ := servedWork(t)

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		// Both are required, so a caller that gives neither learns what to add rather
		// than getting the whole work list instead of an answer.
		{name: "nothing at all", args: nil, want: "repo"},
		{name: "no repo", args: map[string]any{"number": 12}, want: "repo"},
		{name: "blank repo", args: map[string]any{"repo": " ", "number": 12}, want: "repo"},
		{name: "no number", args: map[string]any{"repo": appsRepo}, want: "number"},
		{name: "number is not a number", args: map[string]any{"repo": appsRepo, "number": "twelve"}, want: "number"},
		// GitHub numbers threads from 1, so 0 and a negative count name nothing and are
		// refused as the mistake they are rather than read as "not found".
		{name: "number is zero", args: map[string]any{"repo": appsRepo, "number": 0}, want: "number"},
		{name: "number is negative", args: map[string]any{"repo": appsRepo, "number": -3}, want: "number"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, isErr := callTool(t, workRequest(), url, 43, "get_work_item", tt.args)
			if !isErr || !strings.Contains(text, tt.want) {
				t.Errorf("answer = %q (isError %v), want a tool error naming %q", text, isErr, tt.want)
			}
		})
	}

	// A number nothing was run under is the honest answer that there is no work there,
	// in the same words however the caller got there.
	absent := []struct {
		name   string
		repo   string
		number int
	}{
		{name: "no run under that number", repo: appsRepo, number: 999},
		{name: "a repository with no work", repo: "nobody/nothing", number: 1},
		// A run on a connector no install points at is not this plugin's work, so the
		// thread it is about is not one this tool can read either — even though the hub
		// would have shown it to this caller.
		{name: "another install's repository", repo: "someone/else", number: 7},
	}
	for _, tt := range absent {
		t.Run(tt.name, func(t *testing.T) {
			text, isErr := callTool(t, workRequest(), url, 44, "get_work_item", map[string]any{"repo": tt.repo, "number": tt.number})
			if !isErr || text != "not found" {
				t.Errorf("answer = %q (isError %v), want the tool error \"not found\"", text, isErr)
			}
		})
	}
}

// TestGetWorkItemAnswersForAnyCallerWithACredential is ruling G7 at the tool: "both" means
// an operator's call and an agent's call are both answered — and neither from the
// plugin's own identity.
func TestGetWorkItemAnswersForAnyCallerWithACredential(t *testing.T) {
	for _, tt := range []struct {
		name   string
		header http.Header
	}{
		{name: "operator's call", header: userHeaders(t)},
		{name: "agent's call", header: agentHeaders()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}})}))
			t.Cleanup(srv.Close)

			text, isErr := callTool(t, tt.header, srv.URL, 45, "get_work_item", map[string]any{"repo": appsRepo, "number": 12})
			if isErr {
				t.Fatalf("get_work_item failed for a caller: %s", text)
			}
			if got := decodeJSON[workDetail](t, text); got.Number != 12 || len(got.Runs) != 1 {
				t.Errorf("answer = %q, want issue 12 with its run", text)
			}
		})
	}
}

// TestGetWorkItemWithoutCredentialIsRefused is ruling C5 at this tool's door too: the
// plugin's own identity reads every install, so a call the hub forwarded with no
// credential is refused rather than answered.
func TestGetWorkItemWithoutCredentialIsRefused(t *testing.T) {
	spy := &spyWork{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: observedAgents()}}
	srv := httptest.NewServer(NewHandler("0.1.0", Deps{Work: operatorService(t, spy)}))
	t.Cleanup(srv.Close)

	h := http.Header{}
	h.Set("X-Ainsel-Invocation-Id", "inv-tool-1")
	text, isErr := callTool(t, h, srv.URL, 46, "get_work_item", map[string]any{"repo": appsRepo, "number": 12})
	if !isErr || text != "missing credential" {
		t.Errorf("answer = %q (isError %v), want the tool error \"missing credential\"", text, isErr)
	}

	// And nothing was asked of the hub on the way: the refusal is the whole call.
	if slices.Contains(spy.Calls, "Runs") {
		t.Error("a call with no credential still read the hub")
	}
}

// TestGetWorkItemCarriesTheCallersCredential checks the other half of the rule, and the
// boundary of the read: the credential the hub forwarded is the one the hub is called back
// with, and the agents asked for are the observed groups' and no others.
func TestGetWorkItemCarriesTheCallersCredential(t *testing.T) {
	url, spy := servedWork(t)

	workText(t, url, "get_work_item", map[string]any{"repo": appsRepo, "number": 12})

	if spy.credential != workCred {
		t.Errorf("hub was called with credential %q, want the forwarded one", spy.credential)
	}
	want := []string{refinerAgentID, devAgentID, reviewerAgentID}
	if !slices.Equal(spy.agents, want) {
		t.Errorf("hub was asked for agents %v, want %v", spy.agents, want)
	}
}

// TestGetWorkItemFailureSaysWhatFailed is the same difference list_work draws: a caller
// who is not allowed to see the work is told so, and a caller whose work is unreachable is
// not told that about themselves.
func TestGetWorkItemFailureSaysWhatFailed(t *testing.T) {
	tests := []struct {
		name   string
		client hub.Client
		want   string
	}{
		{name: "hub says no", client: &spyWork{Fake: &hub.Fake{Agents: observedAgents()}, err: &hub.StatusError{Code: http.StatusForbidden}}, want: "forbidden"},
		{name: "hub is down", client: &spyWork{Fake: &hub.Fake{Agents: observedAgents()}, err: errors.New("connection refused")}, want: "hub unavailable"},
		{name: "no hub at all", client: nil, want: "hub not configured"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := servedWorkOver(t, tt.client)

			text, isErr := callTool(t, workRequest(), url, 47, "get_work_item", map[string]any{"repo": appsRepo, "number": 12})
			if !isErr || text != tt.want {
				t.Errorf("answer = %q (isError %v), want the tool error %q", text, isErr, tt.want)
			}
		})
	}

	// A plugin whose work read path was never wired answers the same way: there is
	// nothing configured to answer with.
	t.Run("no read path wired", func(t *testing.T) {
		srv := httptest.NewServer(NewHandler("0.1.0", Deps{}))
		t.Cleanup(srv.Close)

		text, isErr := callTool(t, workRequest(), srv.URL, 48, "get_work_item", map[string]any{"repo": appsRepo, "number": 12})
		if !isErr || text != "hub not configured" {
			t.Errorf("answer = %q (isError %v), want the tool error \"hub not configured\"", text, isErr)
		}
	})
}
