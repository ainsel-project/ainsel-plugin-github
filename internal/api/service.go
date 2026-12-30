// Package api holds the plugin's backend HTTP handlers — the routes declared by
// `api.basePath` in the manifest. The console reaches them only through the AInsel hub
// proxy (which mounts them under /api/v1/plugins/github/api), but they are plain
// handlers with no hub-specific assumptions, so they run unchanged when the plugin is
// started on its own.
package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

// defaultWorkWindow is how far back work is read when the caller does not say. A month
// is long enough to hold the work an admin is asking about and short enough that the
// answer is a page rather than an archive.
const defaultWorkWindow = 30 * 24 * time.Hour

// reasonNoGroups is the additive answer an empty observation gives: the plugin has no
// group to observe yet, so the empty list is a configuration state rather than a quiet
// month. It travels with the empty answer as its reason, and says where the groups are
// set.
const reasonNoGroups = "no groups are observed yet — set the groups to observe in the plugin's Settings or over MCP"

// ErrHubNotConfigured is the service saying it read nothing because there is no hub to
// read it from — a plugin started without HUB_URL. It is an error rather than an empty
// list so a console cannot mistake "nothing was read" for "nothing happened".
var ErrHubNotConfigured = errors.New("api: no hub is configured")

// errStore marks a failure of the plugin's own install store. It matters because it is
// the one failure on this path that is neither the hub's answer nor the caller's fault,
// and gets an answer of its own rather than a 502 that blames a hub that is fine.
var errStore = errors.New("api: install store")

// errGroups marks a failure of the observed-groups read — the plugin's own store of
// which groups to watch. Like errStore it is neither the hub's answer nor the
// caller's fault, and gets an answer of its own.
var errGroups = errors.New("api: observed groups")

// roleNames are the roles an agent's name can spell, in the order they are checked.
const (
	roleRefiner   = "refiner"
	roleDeveloper = "developer"
	roleReviewer  = "reviewer"
)

// GroupSource says which AInsel groups the plugin observes. The names are the whole
// contract: the work read path asks the hub for the agents the caller can see and
// keeps the ones in these groups. Empty is an answer of its own — no group is observed
// yet — and every read of it happens per request, so a group added is a group read.
type GroupSource interface {
	ObservedGroups(ctx context.Context) ([]string, error)
}

// WorkService is the plugin's read path to the work AInsel did on GitHub: the runs of
// the agents in the observed groups, grouped into the issues and pull requests they
// were about, each with the page on GitHub a reader can open.
//
// It is shared by design: the API routes in this package and the MCP tools both ask it
// the same questions, and neither talks to the hub or to the group source on its own.
// Every method is called as the caller on the context (hub.WithCredential) — the hub
// then answers with exactly what that caller may see, and an observed group the caller
// may not read simply answers with no agents, so its runs are absent rather than a
// page-wide failure. There is no background read here: showing a caller work nobody
// asked for is not what these routes are for.
type WorkService struct {
	// hub is the hub to read from, or nil when there is no hub to read from —
	// which every method answers with ErrHubNotConfigured rather than with an empty
	// list that would read like a quiet month.
	hub hub.Client

	// subjects is where the subjects of already-read events are kept, so an event is
	// fetched from the hub at most once. Nil means there is no cache.
	subjects hub.SubjectCache

	// target is the one GitHub this plugin's links are built on — the chart's
	// GITHUB_TARGET_KIND / GITHUB_HOST — and every run links there: an observed
	// agent's work is read on this GitHub, whatever GitHub its events arrived on.
	target forge.Target

	// groups says which groups to observe.
	groups GroupSource

	// now is the clock the default window is measured against. A field so a test can
	// name the moment instead of waiting for one.
	now func() time.Time
}

// NewWorkService builds the read path: the hub to ask, the event-subject cache, the
// GitHub every link points at, and the source of the groups to observe.
func NewWorkService(h hub.Client, subjects hub.SubjectCache, target forge.Target, groups GroupSource) *WorkService {
	return &WorkService{hub: h, subjects: subjects, target: target, groups: groups, now: time.Now}
}

// RoleOf names the role an agent's display name spells as its suffix: "… refiner",
// "…-developer" and the like read as that role, case and separator alike. A name that
// spells no role reads as the empty string — the agent is still listed, it simply
// plays no named role. The hub has no notion of a role; the name an admin gave the
// agent is where the role lives.
func RoleOf(name string) string {
	fields := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(name)), func(r rune) bool {
		return unicode.IsSpace(r) || r == '-' || r == '_' || r == '.' || r == ':' || r == '/'
	})
	if len(fields) == 0 {
		return ""
	}
	switch fields[len(fields)-1] {
	case roleRefiner, roleDeveloper, roleReviewer:
		return fields[len(fields)-1]
	}
	return ""
}

// Filter narrows a Work read. An empty field names no filter rather than an empty value.
type Filter struct {
	// Repo is a repository's full name, "owner/repo".
	Repo string

	// Agent is an agent's id — the runs of that agent and no other.
	Agent string

	// Since is how far back to read. The zero time is the default window.
	Since time.Time
}

// NowRun is a run that has not finished, with the pages on GitHub it is about: the
// issue or pull request it is working on, and — when it is working on a pull request
// that names the issue it closes — that issue too, because that is the thread a reader
// is waiting on.
type NowRun struct {
	work.Run

	URL string

	// IssueURL is empty unless the run's subject is a pull request that says which
	// issue it works on.
	IssueURL string
}

// InvocationWork is the answer to "what is this run about, and what has the rest of the
// work on it cost?": the thread the run belongs to, and what the runs around it add up
// to.
type InvocationWork struct {
	Item work.Item

	// SiblingsCostUSD is the cost of the item's other runs — the run in question is
	// left out, because the slot showing it is already about that one.
	SiblingsCostUSD float64

	// SiblingsCostKnown is false when any of those runs was never priced, which makes
	// the total unknown rather than short.
	SiblingsCostKnown bool
}

// Now returns the runs that are still going, newest first — queued and running, which is
// what AInsel calls work in progress — alongside the additive reason of the answer:
// empty when the answer is not an empty observation, and naming the missing groups when
// it is. A run whose event has left the hub carries no subject and so no URL: the run
// is still happening, and the honest answer is that nothing says where.
func (s *WorkService) Now(ctx context.Context) ([]NowRun, string, error) {
	runs, reason, err := s.activeSince(ctx, time.Time{})
	if err != nil {
		return nil, reason, err
	}
	return runs, reason, nil
}

// activeSince is Now read over a window the caller names: the same runs, the same pages,
// measured back from now to the moment the caller asked for. The zero moment is the
// default window, the same one Work answers with.
func (s *WorkService) activeSince(ctx context.Context, since time.Time) ([]NowRun, string, error) {
	if since.IsZero() {
		since = s.now().Add(-defaultWorkWindow)
	}
	runs, reason, err := s.runs(ctx, since, false)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	web := s.target.WebBase()
	out := make([]NowRun, 0, len(runs))
	for _, r := range work.Active(runs) {
		nr := NowRun{Run: r, URL: forge.SubjectURL(web, r.Subject)}
		// The issue a pull request is closing is worth a link of its own on the Now
		// page: the pull is the work, the issue is the reason.
		if r.Subject.Kind == forge.KindPull {
			if number, ok := work.LinkedIssue(r.Subject.Title, r.Subject.Branch, r.Subject.Body); ok {
				nr.IssueURL = forge.IssueURL(web, r.Subject.Repo, number)
			}
		}
		out = append(out, nr)
	}
	return out, "", nil
}

// Work returns the repositories with work in them, newest activity first, as work.Build
// groups them: one item per issue or pull request, and every pull request filed under
// the issue it references — alongside the additive reason of the answer, empty unless
// the empty answer is an empty observation.
//
// The filters are applied to the runs before that grouping rather than to the answer
// after it, so a filtered list is still a true picture of what is left — an agent's own
// work, with its pulls still nested in the issues they close — and not a full thread
// with the other agents' runs cut out of the middle of it.
func (s *WorkService) Work(ctx context.Context, f Filter) ([]work.RepoGroup, string, error) {
	since := f.Since
	if since.IsZero() {
		since = s.now().Add(-defaultWorkWindow)
	}

	runs, reason, err := s.runs(ctx, since, true)
	if err != nil || reason != "" {
		return nil, reason, err
	}
	if f.Agent != "" {
		runs = runsOfAgent(runs, f.Agent)
	}

	groups := work.Build(s.target.WebBase(), runs)
	if f.Repo != "" {
		groups = groupsWithRepo(groups, f.Repo)
	}
	return groups, "", nil
}

// Item returns the one issue or pull request a repository is being asked about,
// including a pull request the work list nests under its issue — which is why this
// searches the nested pulls and not only the top level. It returns nil, with no error,
// when nothing was run under that number: "no work here" is the answer, not a failure.
//
// GitHub numbers a repository's issues and pull requests in one shared sequence, so a
// number names one thread and the item's subject says which. The numbers are only unique
// within their repository, which is why the route asks for one too.
func (s *WorkService) Item(ctx context.Context, repo string, number int) (*work.Item, error) {
	groups, _, err := s.Work(ctx, Filter{Repo: repo})
	if err != nil {
		return nil, err
	}
	// A repository is one group, or none when nothing was run in it.
	if len(groups) == 0 {
		return nil, nil
	}
	for _, it := range readingOrder(groups[0].Items) {
		if it.Subject.Number == number {
			found := it
			return &found, nil
		}
	}
	return nil, nil
}

// InvocationWork returns the item a run belongs to and what the item's other runs have
// cost. It returns nil, with no error, when the run is not in this plugin's work: it
// belongs to an agent no observed group holds, or its event carried no subject, and
// either way there is nothing here to say what it was about.
func (s *WorkService) InvocationWork(ctx context.Context, id string) (*InvocationWork, error) {
	runs, reason, err := s.runs(ctx, s.now().Add(-defaultWorkWindow), true)
	if err != nil || reason != "" {
		return nil, err
	}

	// The run has to be one of the observed agents' before anything is said about it:
	// the work list below would drop another agent's run anyway, and finding it
	// dropped is not the same as never having been asked.
	if !holdsRun(runs, id) {
		return nil, nil
	}

	for _, g := range work.Build(s.target.WebBase(), runs) {
		for _, it := range readingOrder(g.Items) {
			if !holdsRun(it.Runs, id) {
				continue
			}
			cost, known := costOf(siblingsOf(it, id))
			return &InvocationWork{
				Item:              it,
				SiblingsCostUSD:   cost,
				SiblingsCostKnown: known,
			}, nil
		}
	}
	// The run is ours but shows no work: its subject has no number, so there is no
	// thread to put it in.
	return nil, nil
}

// -- the reads every answer is built from ---------------------------------------------

// runs reads the runs of the observed groups since a moment, and says which display
// name and role each one's agent has.
//
// Which agents to read comes from two reads: the groups to observe from the group
// source, and the agents the caller can see from the hub — kept down to those in an
// observed group. A group the caller may not read simply names no agent in the hub's
// answer, so its runs are absent from the page rather than a failure of it. One
// invocations listing is then read once, as the caller, and kept down to those agents.
//
// The reason of the answer travels with the runs: empty for every answer but the empty
// observation — no group observed yet — where it says so.
//
// costs says whether the answer is a page that shows what a run cost. A page that does
// not — the now page — asks for no costs and the hub's metrics endpoint is never called.
func (s *WorkService) runs(ctx context.Context, since time.Time, costs bool) ([]work.Run, string, error) {
	if s.hub == nil {
		return nil, "", ErrHubNotConfigured
	}

	groups, err := s.observedGroups(ctx)
	if err != nil {
		return nil, "", err
	}
	if len(groups) == 0 {
		// No group observed, no agents to read, and nothing to ask the hub about:
		// an empty answer with its reason, rather than an error or a quiet month.
		return []work.Run{}, reasonNoGroups, nil
	}

	agents, err := s.hub.ListAgents(ctx)
	if err != nil {
		return nil, "", err
	}

	observed := make(map[string]bool, len(groups))
	for _, name := range groups {
		observed[name] = true
	}

	// The agents to read: the ones the caller can see that live in an observed group,
	// each named once however many observed groups list it. The display name and role
	// of each come from that name — the hub has no notion of a role.
	var ids []string
	seen := make(map[string]bool, len(agents))
	names := make(map[string]string, len(agents))
	roles := make(map[string]string, len(agents))
	for _, agent := range agents {
		if agent.ID == "" || !observed[agent.GroupName] || seen[agent.ID] {
			continue
		}
		seen[agent.ID] = true
		ids = append(ids, agent.ID)
		if agent.Name != "" {
			names[agent.ID] = agent.Name
		}
		if role := RoleOf(agent.Name); role != "" {
			roles[agent.ID] = role
		}
	}
	if len(ids) == 0 {
		// Every observed group answered with no agent the caller can see, or holds no
		// agent at all: nothing to read, and no error — the groups are observed, the
		// work simply is not there.
		return []work.Run{}, "", nil
	}

	runs, err := s.hub.Runs(ctx, hub.RunsQuery{
		Agents: ids,
		Since:  since,
		Costs:  costs,
		Cache:  s.subjects,
	})
	if err != nil {
		return nil, "", err
	}

	// The display name and role from the agent's name, and the run counted once
	// whatever the listing above handed back — the same run seen through two groups
	// is one run. An agent the hub would not name keeps its id as its display name.
	out := make([]work.Run, 0, len(runs))
	counted := make(map[string]bool, len(runs))
	for _, r := range runs {
		if r.ID != "" && counted[r.ID] {
			continue
		}
		if r.ID != "" {
			counted[r.ID] = true
		}
		r.AgentName = names[r.Agent]
		if r.AgentName == "" {
			r.AgentName = r.Agent
		}
		if role, ok := roles[r.Agent]; ok {
			r.Role = role
		}
		out = append(out, r)
	}
	return out, "", nil
}

// observedGroups reads the groups to observe. A nil source observes nothing; a source
// that cannot answer is the plugin's own failure, wrapped so the routes give it an
// answer of its own rather than one that blames the hub.
func (s *WorkService) observedGroups(ctx context.Context) ([]string, error) {
	if s.groups == nil {
		return nil, nil
	}
	groups, err := s.groups.ObservedGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errGroups, err)
	}
	return groups, nil
}

// -- the shapes the answers are read out of --------------------------------------------

// runsOfAgent is the runs one agent ran, in the order they came.
func runsOfAgent(runs []work.Run, agent string) []work.Run {
	out := make([]work.Run, 0, len(runs))
	for _, r := range runs {
		if r.Agent == agent {
			out = append(out, r)
		}
	}
	return out
}

// groupsWithRepo is the one group for a repository, or none.
func groupsWithRepo(groups []work.RepoGroup, repo string) []work.RepoGroup {
	out := make([]work.RepoGroup, 0, 1)
	for _, g := range groups {
		if g.Repo == repo {
			out = append(out, g)
		}
	}
	return out
}

// readingOrder lists a repository's items the way the work list shows them: each
// top-level thread, then the pulls filed under it. It is what lets a route that asks for
// one number find a pull request the list itself keeps nested.
func readingOrder(items []work.Item) []work.Item {
	out := make([]work.Item, 0, len(items))
	for _, it := range items {
		out = append(out, it)
		out = append(out, it.PRs...)
	}
	return out
}

// holdsRun reports whether one of these runs is the one asked about.
func holdsRun(runs []work.Run, id string) bool {
	for _, r := range runs {
		if r.ID == id {
			return true
		}
	}
	return false
}

// siblingsOf is an item's runs other than the run asked about — the rest of the work on
// the same issue or pull request.
func siblingsOf(it work.Item, id string) []work.Run {
	out := make([]work.Run, 0, len(it.Runs))
	for _, r := range it.Runs {
		if r.ID != id {
			out = append(out, r)
		}
	}
	return out
}

// costOf adds up the runs whose cost was measured and reports whether all of them were —
// the same pair work.Build reports for an item's own runs, here for the siblings' round.
// One unpriced run makes the total unknown rather than short: a cost nobody measured is
// an absence, not a zero, and a slot that shows one as $0.00 tells the admin their agent
// was free.
func costOf(runs []work.Run) (float64, bool) {
	var total float64
	known := true
	for _, r := range runs {
		if !r.CostKnown {
			known = false
			continue
		}
		total += r.CostUSD
	}
	return total, known
}
