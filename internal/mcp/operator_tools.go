// operator_tools.go is the read-only side of the endpoint: the work AInsel did on
// GitHub, read back out of the hub's own record of it. The agent tools in
// agent_tools.go act as a role's App; these tools touch no GitHub at all, which is
// why they ask nothing of the token source and answer for any caller — the
// manifest declares them "both", so an operator gets them as github_list_work and
// github_get_work_item and an agent gets the same tools as plain list_work and
// get_work_item.
//
// What a caller sees is what that caller's forwarded credential lets the hub show
// (ruling C5): the read goes back over the hub with the credential the call
// arrived with, and a call that arrived without one is refused. Which
// repositories are readable at all is set by the install store — the plugin shows
// no work from a GitHub it was never installed on.

package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/tooldesc"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

// operatorTools holds what the work reads need — the same read path the API's work
// routes serve, so a tool and a route cannot give two different pictures of one
// week — and registers the tool set.
type operatorTools struct {
	deps Deps
}

func newOperatorTools(deps Deps) *operatorTools {
	return &operatorTools{deps: deps}
}

// register puts the work tools on the server for every caller, as the agent tools
// are: the hub lists with its own credential and filters by mcp.audience itself,
// so hiding these from some caller would tell the hub the plugin has fewer tools
// than it does.
func (o *operatorTools) register(s *mcpserver.MCPServer) {
	s.AddTool(listWorkTool(), o.listWork)
	s.AddTool(getWorkItemTool(), o.getWorkItem)
}

// -- the tools ----------------------------------------------------------------

// listWorkTool is the tool a caller asks when it wants to know what AInsel has been
// working on. The description names no qualified tool name: an operator reaches
// this tool through AInsel as github_list_work and an agent through the hub as
// plain list_work, and one description has to serve both.
func listWorkTool() mcp.Tool {
	return mcp.NewTool("list_work",
		mcp.WithDescription(tooldesc.Description("list_work")),
		mcp.WithString("repo", mcp.Description(`Narrow to one repository, by full name ("owner/repo"). Omit it for every repository this plugin was installed on.`)),
		// An id, not a display name (ruling C3): the id is what a run's agent
		// holds and what the install maps to a role, so a name typed here simply
		// matches nothing.
		mcp.WithString("agent", mcp.Description(`Narrow to one agent, by its id (e.g. "a-b626d516"). What is left is still whole threads, with the other agents' runs cut out of them.`)),
		mcp.WithString("since", mcp.Description(`How far back to read: a whole number of days ("7d") or a moment in RFC 3339. Defaults to the last 30 days.`)),
		// The work tools state closed-world rather than inheriting the agent
		// tools' open-world hint: they read the hub's record of runs and never
		// contact GitHub, so the answer is complete for what it covers. Listed
		// after readOnlyHints, this one wins over it.
		readOnlyHints(),
		mcp.WithOpenWorldHintAnnotation(false),
	)
}

// listWork answers a tools/call for list_work.
func (o *operatorTools) listWork(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if refused := requireCredential(ctx); refused != nil {
		return refused, nil
	}
	if o.deps.Work == nil {
		// No read path was wired: there is nothing to ask, which is the same
		// answer as a plugin started without a hub and is worded as one.
		return mcp.NewToolResultError(workFailure(api.ErrHubNotConfigured)), nil
	}

	// The filters narrow the runs before work.Build groups them (the service's
	// doing), so what comes back is still threads rather than a run log with
	// holes in it.
	repo := strings.TrimSpace(req.GetString("repo", ""))
	agent := strings.TrimSpace(req.GetString("agent", ""))
	since, err := parseSince(req.GetString("since", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	groups, _, err := o.deps.Work.Work(ctx, api.Filter{Repo: repo, Agent: agent, Since: since})
	if err != nil {
		return mcp.NewToolResultError(workFailure(err)), nil
	}

	// One flat list across the repositories, each item carrying its own
	// repository: the answer is read per thread, and a caller that asked for
	// everything gets the threads, not the grouping.
	items := make([]toolItem, 0, len(groups))
	for _, g := range groups {
		for _, it := range g.Items {
			items = append(items, compactItem(it))
		}
	}
	return jsonResult(map[string]any{"items": items})
}

// getWorkItemTool is the tool that reads one thread: what ran on it, what it cost, and
// the page to read it at. Both arguments are required — a number is only unique inside
// its repository, and a caller that names neither is asking list_work's question.
func getWorkItemTool() mcp.Tool {
	return mcp.NewTool("get_work_item",
		mcp.WithDescription(tooldesc.Description("get_work_item")),
		mcp.WithString("repo", mcp.Required(), mcp.Description(`The repository's full name ("owner/repo").`)),
		// An integer rather than a string: a number typed as text is the common
		// mistake, and a schema that says integer lets a client catch it before
		// the call.
		mcp.WithInteger("number", mcp.Required(), mcp.Description("The issue or pull request number within the repository.")),
		// The work tools state closed-world rather than inheriting the agent tools'
		// open-world hint: they read the hub's record of runs and never contact GitHub,
		// so the answer is complete for what it covers. Listed after readOnlyHints,
		// this one wins over it.
		readOnlyHints(),
		mcp.WithOpenWorldHintAnnotation(false),
	)
}

// getWorkItem answers a tools/call for get_work_item: the one thread named by repository
// and number, with the runs that made it.
func (o *operatorTools) getWorkItem(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if refused := requireCredential(ctx); refused != nil {
		return refused, nil
	}
	if o.deps.Work == nil {
		// No read path was wired: there is nothing to ask, which is the same answer as
		// a plugin started without a hub and is worded as one.
		return mcp.NewToolResultError(workFailure(api.ErrHubNotConfigured)), nil
	}

	// Both arguments are needed, and each refusal names the one it is missing: a caller
	// that gave neither learns what to add.
	repo := strings.TrimSpace(req.GetString("repo", ""))
	if repo == "" {
		return mcp.NewToolResultError(`required argument "repo" is missing`), nil
	}
	number, refusal := numberOf(req)
	if refusal != "" {
		return mcp.NewToolResultError(refusal), nil
	}

	item, err := o.deps.Work.Item(ctx, repo, number)
	if err != nil {
		return mcp.NewToolResultError(workFailure(err)), nil
	}
	// Nothing was run under that number — or the plugin was never installed on that
	// repository. "no work here" is the honest answer, and an error is how a caller
	// learns to look somewhere else.
	if item == nil {
		return mcp.NewToolResultError("not found"), nil
	}
	return jsonResult(detailOf(*item))
}

// -- the answers, in the shape the caller reads them ---------------------------

// toolItem is one issue or pull request as list_work lists it: enough to point at
// the work and price it, with the pull requests of a thread nested under the issue
// they close.
type toolItem struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	URL    string `json:"url"`

	// CostUSD is null when any run of the item was never priced — AInsel's token
	// metrics only reach back seven days (ruling C6) — so an unknown cost reads
	// as unknown rather than as a free week.
	CostUSD    *float64 `json:"costUsd"`
	DurationMs int64    `json:"durationMs"`
	Runs       int      `json:"runs"`

	LastActivity string     `json:"lastActivity"`
	PRs          []toolItem `json:"prs"`
}

// compactItem reduces a work item to the list shape, pulls and all: a thread's own
// runs counted, its finished time summed, its nested pull requests kept nested —
// the page a caller opens is per thread, and so is the work behind it.
func compactItem(it work.Item) toolItem {
	prs := make([]toolItem, 0, len(it.PRs))
	for _, pr := range it.PRs {
		prs = append(prs, compactItem(pr))
	}
	return toolItem{
		Repo:         it.Subject.Repo,
		Number:       it.Subject.Number,
		Kind:         string(it.Subject.Kind),
		Title:        it.Subject.Title,
		URL:          it.URL,
		CostUSD:      costOf(it.CostUSD, it.CostKnown),
		DurationMs:   it.Duration.Milliseconds(),
		Runs:         len(it.Runs),
		LastActivity: formatTime(it.LastActivity),
		PRs:          prs,
	}
}

// costOf hands a measured cost back as a pointer and an unmeasured one as nil,
// which marshals to a JSON null: the absence of a number is what says nobody
// priced this, where a 0 would say it was free.
func costOf(usd float64, known bool) *float64 {
	if !known {
		return nil
	}
	return &usd
}

// toolDetail is one thread as get_work_item reads it: the same identity as a toolItem,
// but with the runs themselves rather than a count of them, and the nested pull requests
// left compact — the caller asked about one thread, and only that one is expanded.
type toolDetail struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	URL    string `json:"url"`

	CostUSD    *float64   `json:"costUsd"`
	DurationMs int64      `json:"durationMs"`
	Runs       []toolRun  `json:"runs"`
	PRs        []toolItem `json:"prs"`
}

// toolRun is one run of a thread: who ran it, in which role, how it ended, and what it
// cost — null when nobody measured.
type toolRun struct {
	ID        string  `json:"id"`
	Agent     string  `json:"agent"`
	AgentName string  `json:"agentName,omitempty"`
	Role      string  `json:"role"`
	Status    string  `json:"status"`
	Start     string  `json:"start"`
	End       *string `json:"end"`

	CostUSD *float64 `json:"costUsd"`
}

// detailOf expands a work item to the read-one shape: the runs spelled out one by one,
// the nested pull requests left compact.
func detailOf(it work.Item) toolDetail {
	runs := make([]toolRun, 0, len(it.Runs))
	for _, r := range it.Runs {
		runs = append(runs, toolRun{
			ID:        r.ID,
			Agent:     r.Agent,
			AgentName: r.AgentName,
			Role:      r.Role,
			Status:    r.Status,
			Start:     formatTime(r.Start),
			End:       formatTimePtr(r.End),
			CostUSD:   costOf(r.CostUSD, r.CostKnown),
		})
	}
	prs := make([]toolItem, 0, len(it.PRs))
	for _, pr := range it.PRs {
		prs = append(prs, compactItem(pr))
	}
	return toolDetail{
		Repo:       it.Subject.Repo,
		Number:     it.Subject.Number,
		Kind:       string(it.Subject.Kind),
		Title:      it.Subject.Title,
		URL:        it.URL,
		CostUSD:    costOf(it.CostUSD, it.CostKnown),
		DurationMs: it.Duration.Milliseconds(),
		Runs:       runs,
		PRs:        prs,
	}
}

// formatTimePtr is formatTime for a run that may not have finished, whose end is already
// a pointer: nil stays nil — a run still going has no finished moment to name — and a
// finished run's end is written out.
func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

// -- what a tool says when it cannot answer ------------------------------------

// requireCredential is ruling C5 at the tool's door: a call the hub forwarded
// with no credential is refused rather than answered from the plugin's own
// identity, which sees every install. nil means there is a credential and the
// tool may go on.
func requireCredential(ctx context.Context) *mcp.CallToolResult {
	if _, ok := hub.CredentialFromContext(ctx); ok {
		return nil
	}
	return mcp.NewToolResultError("missing credential")
}

// parseSince reads list_work's `since` argument the way the API reads its `since`
// query parameter — the same grammar in both places, so one caller's week is never
// another caller's month: a whole number of days back ("7d"), a moment in
// RFC 3339, or nothing, which is the service's own default window.
//
// A value that is neither is refused with an error naming `since`, rather than
// read as the default: a caller that asks for six days and is handed a month has
// been told something it did not ask.
func parseSince(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	if d, ok := daysBack(raw); ok {
		return time.Now().Add(-d), nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid since %q: give a window in days (\"7d\") or a moment in RFC 3339", raw)
	}
	return at, nil
}

// daysBack is the "<N>d" form: a whole number of days back from now. A negative
// count is not a window into the future, and a non-integer is not a window at all.
func daysBack(raw string) (time.Duration, bool) {
	digits, found := strings.CutSuffix(raw, "d")
	if !found {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 0 {
		return 0, false
	}
	return time.Duration(n) * 24 * time.Hour, true
}

// workFailure names what the read could not do, in the one piece of wording a
// caller reads: which failure it is and nothing more. The hub's own error text can
// name a resource the caller may not be allowed to see, and a tool result goes to
// whoever asked.
func workFailure(err error) string {
	var se *hub.StatusError
	if errors.As(err, &se) && se.Code == http.StatusForbidden {
		// The caller's own credential was refused: this is theirs to act on.
		return "forbidden"
	}
	if errors.Is(err, api.ErrHubNotConfigured) {
		// Not the caller's fault and not the hub's: there is no hub to ask.
		return "hub not configured"
	}
	// A failure of the plugin's own install store lands here too: it is neither
	// the caller's to fix nor the hub's to answer for, and "hub unavailable"
	// would blame the one thing that did not fail. It is the closest wording
	// available without telling the caller about a store they cannot reach.
	return "hub unavailable"
}
