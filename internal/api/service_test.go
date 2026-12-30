package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

// The GitHub the service links to, and the repositories the observed agents worked on.
// A host of its own rather than github.com, so a service that ignored the target it was
// handed and hardcoded the cloud would fail here rather than look right.
//
// Expected URLs are written out in full from these rather than rebuilt with the helpers
// that produce them, so a change to the link shape fails here.
const (
	testWeb   = "https://ghe.example.test"
	appsRepo  = "acme/apps"
	otherRepo = "acme/other"
	otherGit  = "someone/else"
)

// testTarget is the configured GitHub: an Enterprise Server host, so a link built from
// it differs from the cloud's and a service that hardcoded github.com fails here.
var testTarget = forge.Target{Kind: forge.TargetEnterprise, Host: "ghe.example.test"}

// The groups of the fixture: the one observed, one another group the caller can see but
// nothing observes, and one the caller may not read at all — a group the hub's agent
// list simply does not answer agents for.
const (
	observedGroup = "g-observed"
	otherGroup    = "g-elsewhere"
)

// The agents of the fixture by id: the three roles by the display names that spell
// them, one agent whose name spells no role, and one in a group nobody observes.
const (
	agentRefiner   = "a-dd63ebe8"
	agentDeveloper = "a-b626d516"
	agentReviewer  = "a-5950e4c3"
	agentPlanner   = "a-planner"
	agentForeign   = "a-foreign"
)

// day is the date the fixture runs hang off; the times below read as clock times on
// it. It is a fixed distance back from now rather than a calendar date:
// hub.Fake.Runs filters by since, and a fixed date stops being answerable for once
// the default 30-day window passes it.
var day = time.Now().UTC().Add(-24 * time.Hour).Truncate(24 * time.Hour)

// at is a run time on the fixture day: at(9, 30) is 09:30 UTC.
func at(hour, minute int) time.Time {
	return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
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

// fixtureAgents are the agents the hub's ListAgents answers as the caller: the ids the
// fixture runs carry, each under a display name and the group it belongs to. The
// foreign agent is visible to the caller — it simply lives in a group nobody observes.
func fixtureAgents() []hub.Ref {
	return []hub.Ref{
		{ID: agentRefiner, Name: "ainsel refiner", GroupName: observedGroup},
		{ID: agentDeveloper, Name: "ainsel developer", GroupName: observedGroup},
		{ID: agentReviewer, Name: "ainsel reviewer", GroupName: observedGroup},
		{ID: agentPlanner, Name: "planner", GroupName: observedGroup},
		{ID: agentForeign, Name: "outsider", GroupName: otherGroup},
	}
}

// fixtureRuns are the runs of the fixture agents: two on issue #12, two on the pull
// request that closes it (one of them still running and unpriced), one queued on
// another repository, one whose event carried no subject, one by the agent whose name
// spells no role, and one by the foreign agent — the run the work list must never see.
func fixtureRuns() []work.Run {
	return []work.Run{
		{
			ID: "inv-1", Agent: agentRefiner, Status: "success",
			Start: at(9, 0), End: ending(at(9, 30)), CostUSD: 0.25, CostKnown: true,
			Subject: issueOf(appsRepo, 12, "Search the word list"),
		},
		{
			ID: "inv-2", Agent: agentDeveloper, Status: "success",
			Start: at(10, 0), End: ending(at(11, 0)), CostUSD: 1.5, CostKnown: true,
			Subject: pullOf(appsRepo, 34, "feat(#12): search the word list", "feat/12-word-list"),
		},
		{
			// Running, and unpriced — the token metrics behind a cost only reach back
			// seven days, so an older run's cost stays unknown rather than becoming $0.
			ID: "inv-3", Agent: agentReviewer, Status: "running",
			Start:   at(12, 0),
			Subject: pullOf(appsRepo, 34, "feat(#12): search the word list", "feat/12-word-list"),
		},
		{
			ID: "inv-4", Agent: agentDeveloper, Status: "success",
			Start: at(13, 0), End: ending(at(13, 10)), CostUSD: 0.5, CostKnown: true,
			Subject: issueOf(appsRepo, 12, "Search the word list"),
		},
		{
			ID: "inv-5", Agent: agentRefiner, Status: "queued",
			Start:   at(14, 0),
			Subject: issueOf(otherRepo, 3, "Ship it"),
		},
		{
			// The event behind this run was past retention, so nothing says what it
			// was about and the work list has no page to name.
			ID: "inv-6", Agent: agentDeveloper, Status: "success",
			Start: at(14, 30), End: ending(at(14, 40)), CostUSD: 0.1, CostKnown: true,
		},
		{
			// An agent whose name spells no role: listed, with no role.
			ID: "inv-8", Agent: agentPlanner, Status: "success",
			Start: at(15, 0), End: ending(at(15, 10)), CostUSD: 0.2, CostKnown: true,
			Subject: issueOf(otherRepo, 5, "Plan it"),
		},
		{
			// An agent in a group nobody observes: the hub can show it to the caller,
			// and it is not this plugin's work.
			ID: "inv-7", Agent: agentForeign, Status: "success",
			Start: at(15, 0), End: ending(at(15, 5)), CostUSD: 9, CostKnown: true,
			Subject: issueOf(otherGit, 7, "Not ours"),
		},
	}
}

// staticGroups is a GroupSource with a fixed answer — the fixture's stand-in for the
// store's table until there is one.
type staticGroups []string

func (g staticGroups) ObservedGroups(context.Context) ([]string, error) { return g, nil }

// failingGroups is a GroupSource that cannot answer — the plugin's own store failing.
type failingGroups struct{ err error }

func (g failingGroups) ObservedGroups(context.Context) ([]string, error) { return nil, g.err }

// spyClient is the fake hub with the answers a hub.Fake cannot give: the `since` a Runs
// call was actually made with, the agents and the whole query it was made with, the
// credential it carried, and a failure to hand back.
type spyClient struct {
	*hub.Fake
	since   time.Time
	agents  []string
	queries []hub.RunsQuery
	// credential is the caller's credential the last hub call carried, "" when it
	// carried none. A hub call without one is a call the real hub would refuse, so
	// the work routes assert that the credential they were handed is the one they
	// pass on.
	credential string
	err        error
}

var _ hub.Client = (*spyClient)(nil)

func (c *spyClient) Runs(ctx context.Context, q hub.RunsQuery) ([]work.Run, error) {
	c.since = q.Since
	c.agents = append([]string(nil), q.Agents...)
	c.queries = append(c.queries, q)
	c.credential, _ = hub.CredentialFromContext(ctx)
	if c.err != nil {
		return nil, c.err
	}
	return c.Fake.Runs(ctx, q)
}

func (c *spyClient) ListAgents(ctx context.Context) ([]hub.Ref, error) {
	c.credential, _ = hub.CredentialFromContext(ctx)
	if c.err != nil {
		return nil, c.err
	}
	return c.Fake.ListAgents(ctx)
}

// RunsQueries returns the query every Runs call was asked with, oldest first.
func (c *spyClient) RunsQueries() []hub.RunsQuery {
	return append([]hub.RunsQuery(nil), c.queries...)
}

// sameStrings reports whether two lists name the same strings in the same order.
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// newSpy builds the spy over the fixture runs and agents.
func newSpy() *spyClient {
	return &spyClient{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: fixtureAgents()}}
}

// testService builds the service every test reads: the fixture hub, the fixture GitHub,
// and the one observed group.
func testService(t *testing.T) *WorkService {
	t.Helper()
	return NewWorkService(newSpy(), nil, testTarget, staticGroups{observedGroup})
}

// TestRunsFromObservedGroupsOnly is the shape of the whole read: the agents to read
// are the ones the caller can see that live in an observed group, the invocations are
// read once for that set, and a run of an agent in no observed group is never shown —
// not even when the hub would have shown it to this caller.
func TestRunsFromObservedGroupsOnly(t *testing.T) {
	spy := newSpy()
	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup})

	groups, reason, err := svc.Work(context.Background(), Filter{})
	if err != nil || reason != "" {
		t.Fatalf("Work: %v (reason %q)", err, reason)
	}
	if len(spy.agents) == 0 {
		t.Fatal("the hub was never asked for runs")
	}
	for _, id := range spy.agents {
		if id == agentForeign {
			t.Errorf("the hub was asked for an agent outside every observed group: %v", spy.agents)
		}
	}
	for _, g := range groups {
		if g.Repo == otherGit {
			t.Fatalf("group %q belongs to an agent no observed group holds", g.Repo)
		}
	}
}

// TestRoleFromNameSuffix is the role rule on its own: the role is the name's last
// word, whatever separator or case it arrives in, and a name that spells none spells
// no role.
func TestRoleFromNameSuffix(t *testing.T) {
	tests := []struct{ name, want string }{
		{"ainsel refiner", "refiner"},
		{"ainsel-developer", "developer"},
		{"Reviewer", "reviewer"},
		{"refiner", "refiner"},
		{"planner", ""},
		{"refiner team", ""},
		{"", ""},
		{"  ", ""},
	}
	for _, tt := range tests {
		if got := RoleOf(tt.name); got != tt.want {
			t.Errorf("RoleOf(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestAgentWithoutRoleSuffix is the other half of the rule: an agent whose name spells
// no role is still listed — its runs are its group's work, with an empty role.
func TestAgentWithoutRoleSuffix(t *testing.T) {
	svc := testService(t)

	groups, _, err := svc.Work(context.Background(), Filter{})
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	found := false
	for _, g := range groups {
		if g.Repo != otherRepo {
			continue
		}
		for _, it := range readingOrder(g.Items) {
			if it.Subject.Number != 5 {
				continue
			}
			found = true
			if len(it.Runs) != 1 {
				t.Fatalf("issue 5 has %d runs, want 1", len(it.Runs))
			}
			if got := it.Runs[0].Role; got != "" {
				t.Errorf("role = %q, want empty (the name spells no role)", got)
			}
		}
	}
	if !found {
		t.Error("the unrolled agent's thread is missing from the work list")
	}
}

// TestUnreadableGroupIsSkipped is review focus 1: a group the caller may not read
// answers with no agents in the hub's list — so its runs are simply absent, and the
// page is a page, not a 403.
func TestUnreadableGroupIsSkipped(t *testing.T) {
	spy := newSpy()
	// The caller may not read the blind group: the hub's answer as them names no
	// agent in it — and the runs its agents made go unread with it.
	spy.Fake.SeedRuns = append(spy.Fake.SeedRuns, work.Run{
		ID: "inv-blind", Agent: "a-blind", Status: "success",
		Start: at(16, 0), End: ending(at(16, 5)),
		Subject: issueOf("blind/repo", 1, "Not visible"),
	})

	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup, "g-blind"})
	groups, reason, err := svc.Work(context.Background(), Filter{})
	if err != nil {
		t.Fatalf("Work failed on a group the caller cannot read: %v", err)
	}
	if reason != "" {
		t.Errorf("reason = %q, want none (the groups are observed)", reason)
	}
	for _, g := range groups {
		if g.Repo == "blind/repo" {
			t.Errorf("group %q is the unreadable group's work", g.Repo)
		}
	}
	for _, id := range spy.agents {
		if id == "a-blind" {
			t.Errorf("the hub was asked for the unreadable group's agent: %v", spy.agents)
		}
	}
}

// TestRunsDeduplicatedByInvocationID is review focus 3: a run seen through two groups
// is one run. The agent named once however many observed groups list it, and a run
// the listing hands back twice counted once.
func TestRunsDeduplicatedByInvocationID(t *testing.T) {
	spy := newSpy()
	// The same agent listed under two observed groups, and a run answered twice.
	spy.Fake.Agents = append(spy.Fake.Agents,
		hub.Ref{ID: agentRefiner, Name: "ainsel refiner", GroupName: "g-second"},
	)
	spy.Fake.SeedRuns = append(spy.Fake.SeedRuns, work.Run{
		ID: "inv-1", Agent: agentRefiner, Status: "success",
		Start: at(9, 0), End: ending(at(9, 30)), CostUSD: 0.25, CostKnown: true,
		Subject: issueOf(appsRepo, 12, "Search the word list"),
	})

	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup, "g-second"})
	groups, _, err := svc.Work(context.Background(), Filter{})
	if err != nil {
		t.Fatalf("Work: %v", err)
	}

	seenAgent := map[string]int{}
	for _, id := range spy.agents {
		seenAgent[id]++
	}
	if seenAgent[agentRefiner] != 1 {
		t.Errorf("agent %q was named %d times, want once", agentRefiner, seenAgent[agentRefiner])
	}

	seenRun := 0
	for _, g := range groups {
		for _, it := range readingOrder(g.Items) {
			for _, r := range it.Runs {
				if r.ID == "inv-1" {
					seenRun++
				}
			}
		}
	}
	if seenRun != 1 {
		t.Errorf("inv-1 appears %d times in the work list, want once", seenRun)
	}
}

// TestNoGroupsObservedReturnsEmptyWithReason is the plugin's whole premise stated at
// its boundary: no group observed means no agents to read and no hub call at all — an
// empty answer that says why, rather than an empty answer that reads like a quiet
// month.
func TestNoGroupsObservedReturnsEmptyWithReason(t *testing.T) {
	spy := newSpy()
	svc := NewWorkService(spy, nil, testTarget, staticGroups{})

	groups, reason, err := svc.Work(context.Background(), Filter{})
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if len(groups) != 0 {
		t.Errorf("Work with no observed groups = %+v, want none", groups)
	}
	if reason == "" {
		t.Error("Work with no observed groups gave no reason")
	}

	now, reason, err := svc.Now(context.Background())
	if err != nil {
		t.Fatalf("Now: %v", err)
	}
	if len(now) != 0 {
		t.Errorf("Now with no observed groups = %+v, want none", now)
	}
	if reason == "" {
		t.Error("Now with no observed groups gave no reason")
	}

	if len(spy.Calls) != 0 {
		t.Errorf("the hub was called with %+v, want no calls at all", spy.Calls)
	}
}

// TestGroupsSourceFailureIsNotBlamedOnTheHub: the group source is the plugin's own
// store, so a failure of it gets an answer of its own rather than a 502 pointing at a
// hub that is fine.
func TestGroupsSourceFailureIsNotBlamedOnTheHub(t *testing.T) {
	svc := NewWorkService(newSpy(), nil, testTarget, failingGroups{err: errors.New("disk on fire")})

	if _, _, err := svc.Work(context.Background(), Filter{}); !errors.Is(err, errGroups) {
		t.Errorf("Work error = %v, want it to wrap errGroups", err)
	}
	if _, _, err := svc.Now(context.Background()); !errors.Is(err, errGroups) {
		t.Errorf("Now error = %v, want it to wrap errGroups", err)
	}
}

// TestNowListsActiveRunsWithTheirPages is the Now page's contract: the runs that have
// not finished, newest first, each with the page on GitHub a reader can open — and a
// run on a pull request that names the issue it closes with its issue page too, because
// that is the thread the work is really for.
func TestNowListsActiveRunsWithTheirPages(t *testing.T) {
	svc := testService(t)

	runs, _, err := svc.Now(context.Background())
	if err != nil {
		t.Fatalf("Now: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("Now returned %d runs, want the 2 that have not finished: %+v", len(runs), runs)
	}

	// The run that started last is the one being waited on.
	if got := runs[0].Run.ID; got != "inv-5" {
		t.Errorf("first run = %q, want inv-5 (started last)", got)
	}
	if got, want := runs[0].URL, testWeb+"/"+otherRepo+"/issues/3"; got != want {
		t.Errorf("run URL = %q, want %q", got, want)
	}
	if runs[0].IssueURL != "" {
		t.Errorf("an issue's issueUrl = %q, want none", runs[0].IssueURL)
	}
	// The role comes from the agent's display name, not from the hub.
	if got := runs[0].Run.Role; got != "refiner" {
		t.Errorf("run role = %q, want %q", got, "refiner")
	}
	if got := runs[0].Run.AgentName; got != "ainsel refiner" {
		t.Errorf("run agentName = %q, want the display name", got)
	}

	pr := runs[1]
	if got := pr.Run.ID; got != "inv-3" {
		t.Fatalf("second run = %q, want inv-3", got)
	}
	// "pull" is the path GitHub serves; "pulls" only redirects to it.
	if got, want := pr.URL, testWeb+"/"+appsRepo+"/pull/34"; got != want {
		t.Errorf("pull run URL = %q, want %q", got, want)
	}
	if got, want := pr.IssueURL, testWeb+"/"+appsRepo+"/issues/12"; got != want {
		t.Errorf("pull run issueUrl = %q, want %q", got, want)
	}
	if got := pr.Run.Role; got != "reviewer" {
		t.Errorf("pull run role = %q, want reviewer", got)
	}
	if got := pr.Run.AgentName; got != "ainsel reviewer" {
		t.Errorf("pull run agentName = %q, want the display name", got)
	}
}

// TestWorkFallsBackToAgentIDWhenHubHasNoDisplayName keeps an unnamed agent's runs
// readable: the display name falls back to the same id that groups its runs.
func TestWorkFallsBackToAgentIDWhenHubHasNoDisplayName(t *testing.T) {
	spy := newSpy()
	agents := fixtureAgents()
	for i := range agents {
		agents[i].Name = ""
	}
	spy.Fake.Agents = agents
	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup})

	runs, _, err := svc.Now(context.Background())
	if err != nil {
		t.Fatalf("Now: %v", err)
	}
	if len(runs) == 0 {
		t.Fatal("Now returned no runs; the fixture must exercise the fallback")
	}
	for _, run := range runs {
		if run.AgentName != run.Agent {
			t.Errorf("run %s agentName = %q, want its id %q", run.ID, run.AgentName, run.Agent)
		}
	}
}

// TestWorkGroupsTheRunsTheHubAnswered is the work list as work.Build groups it — one
// repository per GitHub, the pull request filed under the issue it closes, every item
// with a page of its own — with the foreign agent's runs left out because no observed
// group holds it.
func TestWorkGroupsTheRunsTheHubAnswered(t *testing.T) {
	svc := testService(t)

	groups, _, err := svc.Work(context.Background(), Filter{})
	if err != nil {
		t.Fatalf("Work: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("Work returned %d repo groups, want 2: %+v", len(groups), groups)
	}
	for _, g := range groups {
		if g.URL == "" {
			t.Errorf("group %q has no URL", g.Repo)
		}
		if g.Repo == otherGit {
			t.Fatalf("group %q is an unobserved agent's work and must not be listed", g.Repo)
		}
		for _, it := range g.Items {
			checkItemURL(t, g.Repo, it)
		}
	}

	apps := groupOf(t, groups, appsRepo)
	if got, want := apps.URL, testWeb+"/"+appsRepo; got != want {
		t.Errorf("apps group URL = %q, want %q", got, want)
	}
	if len(apps.Items) != 1 {
		t.Fatalf("apps group has %d items, want 1 (the pull nests under the issue): %+v",
			len(apps.Items), apps.Items)
	}
	issue := apps.Items[0]
	if issue.Subject.Number != 12 {
		t.Fatalf("top-level item = %d, want issue 12", issue.Subject.Number)
	}
	if got, want := issue.URL, testWeb+"/"+appsRepo+"/issues/12"; got != want {
		t.Errorf("issue URL = %q, want %q", got, want)
	}
	// The issue's own runs, newest first: #4 at 13:10 is later than #1 at 9:30.
	if len(issue.Runs) != 2 || issue.Runs[0].ID != "inv-4" || issue.Runs[1].ID != "inv-1" {
		t.Errorf("issue runs = %+v, want inv-4 then inv-1", issue.Runs)
	}
	if want := 40 * time.Minute; issue.Duration != want {
		t.Errorf("issue duration = %v, want %v", issue.Duration, want)
	}
	if want := 0.75; issue.CostUSD != want || !issue.CostKnown {
		t.Errorf("issue cost = %v (known %v), want %v (known)", issue.CostUSD, issue.CostKnown, want)
	}
	if len(issue.PRs) != 1 {
		t.Fatalf("issue has %d nested pulls, want 1: %+v", len(issue.PRs), issue.PRs)
	}
	pr := issue.PRs[0]
	if got, want := pr.URL, testWeb+"/"+appsRepo+"/pull/34"; got != want {
		t.Errorf("nested pull URL = %q, want %q", got, want)
	}
	// One of the pull's two runs was never priced, so the pull's total is unknown
	// rather than the sum of the part that was.
	if pr.CostKnown {
		t.Errorf("pull costKnown = true, want false (one run is unpriced)")
	}
}

// groupOf is the group for one repository, failing the test when there is none.
func groupOf(t *testing.T, groups []work.RepoGroup, repo string) work.RepoGroup {
	t.Helper()
	for _, g := range groups {
		if g.Repo == repo {
			return g
		}
	}
	t.Fatalf("no group for %s in %+v", repo, groups)
	return work.RepoGroup{}
}

// checkItemURL asserts an item — and every pull nested in it — has a page to link to.
func checkItemURL(t *testing.T, repo string, it work.Item) {
	t.Helper()
	if it.URL == "" {
		t.Errorf("item %d in %s has no URL", it.Subject.Number, repo)
	}
	for _, pr := range it.PRs {
		checkItemURL(t, repo, pr)
	}
}

// TestWorkNamesEachObservedAgentOnce pins the read's shape: the hub is asked for the
// observed agents' runs once, each agent named once.
func TestWorkNamesEachObservedAgentOnce(t *testing.T) {
	spy := newSpy()
	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup})

	if _, _, err := svc.Work(context.Background(), Filter{}); err != nil {
		t.Fatalf("Work: %v", err)
	}
	seen := map[string]int{}
	for _, id := range spy.agents {
		seen[id]++
	}
	for _, id := range []string{agentRefiner, agentDeveloper, agentReviewer, agentPlanner} {
		if seen[id] != 1 {
			t.Errorf("agent %q was named %d times, want once", id, seen[id])
		}
	}
	if len(spy.agents) != 4 {
		t.Errorf("agents = %v, want the 4 observed ones", spy.agents)
	}
}

// TestWorkFiltersByRepoAndAgent checks the two filters the console's work page offers.
// They filter the runs, not the answer: an agent's list is that agent's work with the
// nesting intact, not the full thread with the other agents' runs cut out of it.
func TestWorkFiltersByRepoAndAgent(t *testing.T) {
	svc := testService(t)
	ctx := context.Background()

	t.Run("repo", func(t *testing.T) {
		groups, _, err := svc.Work(ctx, Filter{Repo: appsRepo})
		if err != nil {
			t.Fatalf("Work: %v", err)
		}
		if len(groups) != 1 || groups[0].Repo != appsRepo {
			t.Fatalf("Work(repo) = %+v, want only %s", groups, appsRepo)
		}
	})

	t.Run("agent", func(t *testing.T) {
		groups, _, err := svc.Work(ctx, Filter{Agent: agentDeveloper})
		if err != nil {
			t.Fatalf("Work: %v", err)
		}
		if len(groups) != 1 || groups[0].Repo != appsRepo {
			t.Fatalf("Work(agent) = %+v, want only the apps group", groups)
		}
		items := groups[0].Items
		if len(items) != 1 || items[0].Subject.Number != 12 {
			t.Fatalf("items = %+v, want issue 12 alone at the top level", items)
		}
		if len(items[0].Runs) != 1 || items[0].Runs[0].ID != "inv-4" {
			t.Errorf("issue runs = %+v, want only inv-4", items[0].Runs)
		}
		// The developer's pull request is still the issue's, even though no run of
		// the refiner's or the reviewer's is in the answer.
		if len(items[0].PRs) != 1 || items[0].PRs[0].Subject.Number != 34 {
			t.Errorf("nested pulls = %+v, want pull 34", items[0].PRs)
		}
	})

	t.Run("repo and agent", func(t *testing.T) {
		groups, _, err := svc.Work(ctx, Filter{Repo: otherRepo, Agent: agentRefiner})
		if err != nil {
			t.Fatalf("Work: %v", err)
		}
		if len(groups) != 1 || groups[0].Repo != otherRepo {
			t.Fatalf("Work(repo, agent) = %+v, want only %s", groups, otherRepo)
		}
	})

	t.Run("an agent with no runs", func(t *testing.T) {
		groups, _, err := svc.Work(ctx, Filter{Agent: "nobody"})
		if err != nil {
			t.Fatalf("Work: %v", err)
		}
		if len(groups) != 0 {
			t.Fatalf("Work(nobody) = %+v, want no groups", groups)
		}
	})
}

// TestWorkReadsTheLastThirtyDaysUnlessToldOtherwise pins the default window and the
// override: a console that asks for nothing sees a month of work, and a caller who names
// a moment gets the hub asked for exactly that moment.
func TestWorkReadsTheLastThirtyDaysUnlessToldOtherwise(t *testing.T) {
	svc := testService(t)
	spy := svc.hub.(*spyClient)
	ctx := context.Background()

	if _, _, err := svc.Work(ctx, Filter{}); err != nil {
		t.Fatalf("Work: %v", err)
	}
	want := time.Now().Add(-defaultWorkWindow)
	if d := spy.since.Sub(want); d > time.Minute || d < -time.Minute {
		t.Errorf("default since = %v, want about %v (30 days back)", spy.since, want)
	}

	// A caller who names a moment gets it, and the default does not creep in.
	deadline := at(9, 0)
	if _, _, err := svc.Work(ctx, Filter{Since: deadline}); err != nil {
		t.Fatalf("Work(since): %v", err)
	}
	if !spy.since.Equal(deadline) {
		t.Errorf("since = %v, want %v", spy.since, deadline)
	}
}

// TestWorkPagesAskTheirOwnReads pins the shape of each page's read: the now page asks
// for no costs — it shows work that has not finished, where no cost is shown — while
// the work list and the detail page ask for them.
func TestWorkPagesAskTheirOwnReads(t *testing.T) {
	spy := newSpy()
	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup})
	ctx := context.Background()

	if _, _, err := svc.Now(ctx); err != nil {
		t.Fatalf("Now: %v", err)
	}
	if _, _, err := svc.Work(ctx, Filter{}); err != nil {
		t.Fatalf("Work: %v", err)
	}
	if _, err := svc.InvocationWork(ctx, "inv-1"); err != nil {
		t.Fatalf("InvocationWork: %v", err)
	}

	got := spy.RunsQueries()
	if len(got) != 3 {
		t.Fatalf("hub was asked %d queries, want one per page", len(got))
	}
	if got[0].Costs {
		t.Errorf("the now page asked for costs, want none — it shows no cost and pays no round trip for one")
	}
	if !got[1].Costs || !got[2].Costs {
		t.Errorf("work page costs = %v, detail page costs = %v, want both true", got[1].Costs, got[2].Costs)
	}
	for i, q := range got {
		if len(q.Agents) == 0 {
			t.Errorf("query %d named no agents", i)
		}
	}
}

// TestRunsUseOneInvocationListing: one listing, not one read per agent. Every page's
// query names the whole observed agent set — the caller keeps its own pages down to
// that set after one invocations listing — and no agent is asked about on its own.
func TestRunsUseOneInvocationListing(t *testing.T) {
	// Three observed agents, one listing for all of them.
	spy := &spyClient{Fake: &hub.Fake{
		Agents: []hub.Ref{
			{ID: agentRefiner, Name: "ainsel refiner", GroupName: observedGroup},
			{ID: agentDeveloper, Name: "ainsel developer", GroupName: observedGroup},
			{ID: agentReviewer, Name: "ainsel reviewer", GroupName: observedGroup},
		},
	}}
	svc := NewWorkService(spy, nil, testTarget, staticGroups{observedGroup})

	if _, _, err := svc.Work(context.Background(), Filter{}); err != nil {
		t.Fatalf("Work: %v", err)
	}

	queries := spy.RunsQueries()
	if len(queries) != 1 {
		t.Fatalf("the work page made %d runs queries, want one listing for the three agents", len(queries))
	}
	if !sameStrings(queries[0].Agents, []string{agentRefiner, agentDeveloper, agentReviewer}) {
		t.Errorf("the listing was asked for agents %v, want the observed groups' three", queries[0].Agents)
	}
}

// TestObservedGroupsWithoutVisibleAgentsAsksNothing: the groups are observed but the
// caller can see no agent in them (or the groups hold no agents) — nothing to read,
// and not one invocations request out.
func TestObservedGroupsWithoutVisibleAgentsAsksNothing(t *testing.T) {
	spy := &spyClient{Fake: &hub.Fake{Agents: fixtureAgents()}}
	svc := NewWorkService(spy, nil, testTarget, staticGroups{"g-empty"})

	groups, reason, err := svc.Work(context.Background(), Filter{})
	if err != nil || reason != "" {
		t.Fatalf("Work: %v (reason %q)", err, reason)
	}
	if len(groups) != 0 {
		t.Errorf("Work = %+v, want none", groups)
	}
	if len(spy.queries) != 0 {
		t.Errorf("the hub was asked for runs %d times, want not at all", len(spy.queries))
	}
}

// TestServiceWithoutHubIsAnErrorNotAnEmptyAnswer keeps a plugin with no HUB_URL from
// reading as a plugin with no work: the caller has to be told nothing was read.
func TestServiceWithoutHubIsAnErrorNotAnEmptyAnswer(t *testing.T) {
	svc := NewWorkService(nil, nil, testTarget, staticGroups{observedGroup})

	if _, _, err := svc.Work(context.Background(), Filter{}); !errors.Is(err, ErrHubNotConfigured) {
		t.Errorf("Work error = %v, want ErrHubNotConfigured", err)
	}
	if _, _, err := svc.Now(context.Background()); !errors.Is(err, ErrHubNotConfigured) {
		t.Errorf("Now error = %v, want ErrHubNotConfigured", err)
	}
}

// TestItemFindsOneThread covers the drill-down route's three answers: an issue, a pull
// request that only exists nested under its issue, and a number nobody ran on. GitHub
// numbers issues and pulls in one shared sequence, so a number names one thread — but
// the search still has to reach into the nesting to find the pull.
func TestItemFindsOneThread(t *testing.T) {
	svc := testService(t)
	ctx := context.Background()

	issue, err := svc.Item(ctx, appsRepo, 12)
	if err != nil {
		t.Fatalf("Item(issue 12): %v", err)
	}
	if issue == nil {
		t.Fatal("Item(issue 12) = nil, want the item")
	}
	if len(issue.Runs) != 2 {
		t.Errorf("issue 12 has %d runs, want 2", len(issue.Runs))
	}

	pr, err := svc.Item(ctx, appsRepo, 34)
	if err != nil {
		t.Fatalf("Item(pull 34): %v", err)
	}
	if pr == nil {
		t.Fatal("Item(pull 34) = nil, want the nested item")
	}
	if pr.Subject.Kind != forge.KindPull {
		t.Errorf("Item(34) kind = %q, want pull", pr.Subject.Kind)
	}

	missing, err := svc.Item(ctx, appsRepo, 99)
	if err != nil {
		t.Fatalf("Item(99): %v", err)
	}
	if missing != nil {
		t.Errorf("Item(99) = %+v, want nil (and no error: nobody's work was missing)", missing)
	}

	// Another repository's number is not this repository's thread: numbers are only
	// unique within a repository.
	other, err := svc.Item(ctx, otherRepo, 12)
	if err != nil {
		t.Fatalf("Item(other, 12): %v", err)
	}
	if other != nil {
		t.Errorf("Item(other, 12) = %+v, want nil", other)
	}
}

// TestInvocationWorkReturnsTheItemAndItsSiblings is the invocation slot's question: what
// is this run about, and what has the rest of the work on that cost so far — the sum of
// the other runs of the same issue or pull, never of its own.
func TestInvocationWorkReturnsTheItemAndItsSiblings(t *testing.T) {
	svc := testService(t)
	ctx := context.Background()

	t.Run("an issue with another run", func(t *testing.T) {
		got, err := svc.InvocationWork(ctx, "inv-1")
		if err != nil {
			t.Fatalf("InvocationWork: %v", err)
		}
		if got == nil {
			t.Fatal("InvocationWork = nil, want issue 12")
		}
		if got.Item.Subject.Number != 12 {
			t.Errorf("item = %d, want issue 12", got.Item.Subject.Number)
		}
		if want := 0.5; got.SiblingsCostUSD != want {
			t.Errorf("siblingsCostUsd = %v, want the other run's %v", got.SiblingsCostUSD, want)
		}
		if !got.SiblingsCostKnown {
			t.Errorf("siblingsCostKnown = false, want true (the other run is priced)")
		}
	})

	t.Run("a sibling nobody priced", func(t *testing.T) {
		got, err := svc.InvocationWork(ctx, "inv-2")
		if err != nil {
			t.Fatalf("InvocationWork: %v", err)
		}
		if got == nil {
			t.Fatal("InvocationWork = nil, want pull 34")
		}
		if got.Item.Subject.Number != 34 {
			t.Errorf("item = %d, want pull 34", got.Item.Subject.Number)
		}
		// The other run on this pull is still running and unpriced: the total is
		// unknown, and a console reading it renders "—" rather than "$0.00".
		if got.SiblingsCostKnown {
			t.Errorf("siblingsCostKnown = true, want false")
		}
	})

	t.Run("the only run of its item", func(t *testing.T) {
		got, err := svc.InvocationWork(ctx, "inv-5")
		if err != nil {
			t.Fatalf("InvocationWork: %v", err)
		}
		if got == nil {
			t.Fatal("InvocationWork = nil, want issue 3")
		}
		if got.SiblingsCostUSD != 0 || !got.SiblingsCostKnown {
			t.Errorf("siblings = (%v, known %v), want (0, true): nothing else, nothing unknown",
				got.SiblingsCostUSD, got.SiblingsCostKnown)
		}
	})

	t.Run("not one of ours", func(t *testing.T) {
		// An unobserved agent's run: the work list does not hold it, so the slot has
		// nothing to say about it.
		got, err := svc.InvocationWork(ctx, "inv-7")
		if err != nil {
			t.Fatalf("InvocationWork: %v", err)
		}
		if got != nil {
			t.Errorf("InvocationWork = %+v, want nil", got)
		}
	})

	t.Run("a run with no subject", func(t *testing.T) {
		// The run happened; its event is gone, so no page names what it was about.
		got, err := svc.InvocationWork(ctx, "inv-6")
		if err != nil {
			t.Fatalf("InvocationWork: %v", err)
		}
		if got != nil {
			t.Errorf("InvocationWork = %+v, want nil", got)
		}
	})

	t.Run("no such invocation", func(t *testing.T) {
		got, err := svc.InvocationWork(ctx, "inv-nope")
		if err != nil {
			t.Fatalf("InvocationWork: %v", err)
		}
		if got != nil {
			t.Errorf("InvocationWork = %+v, want nil", got)
		}
	})
}
