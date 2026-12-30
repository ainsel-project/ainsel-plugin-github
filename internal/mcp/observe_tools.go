// observe_tools.go is the observation side of the endpoint: the runs still
// going, the item one invocation belongs to, and the observed groups the whole
// plugin reads its work from. Every tool here is the API's route with the HTTP
// taken off — list_now, get_invocation_work, observe_get and observe_update
// each call the same service method their route's handler calls — so a tool and
// a route cannot give two different pictures of one week.
//
// The reads go back over the hub with the credential the call arrived with
// (ruling C5); a call without one is refused. observe_update is an admin's
// alone, behind the same admin gate the setup and settings tools run — the
// group list decides what every reader of the plugin sees.

package mcp

import (
	"context"

	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/tooldesc"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

// observeTools holds what the observation reads and writes need and registers
// the tool set.
type observeTools struct {
	deps Deps
}

func newObserveTools(deps Deps) *observeTools {
	return &observeTools{deps: deps}
}

// register puts the four tools on the server for every caller, as every other
// tool here is: the hub lists with its own credential and filters by
// mcp.audience itself.
func (o *observeTools) register(s *mcpserver.MCPServer) {
	s.AddTool(listNowTool(), o.listNow)
	s.AddTool(getInvocationWorkTool(), o.getInvocationWork)
	s.AddTool(observeGetTool(), o.observeGet)
	s.AddTool(observeUpdateTool(), o.observeUpdate)
}

// -- the tools ----------------------------------------------------------------

// listNowTool is the tool that answers "what is going right now": the runs the
// observed agents have queued or running.
func listNowTool() mcp.Tool {
	return mcp.NewTool("list_now",
		mcp.WithDescription(tooldesc.Description("list_now")),
		// The observation tools state closed-world like the work tools: they read
		// the hub's record of runs and never contact GitHub.
		readOnlyHints(),
		mcp.WithOpenWorldHintAnnotation(false),
	)
}

// listNow answers a tools/call for list_now: the runs still going, and the
// additive reason of the answer when nothing is going because no group is
// observed yet.
func (o *observeTools) listNow(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if refused := requireCredential(ctx); refused != nil {
		return refused, nil
	}
	if o.deps.Work == nil {
		return mcp.NewToolResultError(workFailure(api.ErrHubNotConfigured)), nil
	}
	// The same read the GET /api/now route answers with: the runs still going,
	// and the reason of the answer when the empty list is an empty observation.
	runs, reason, err := o.deps.Work.Now(ctx)
	if err != nil {
		return mcp.NewToolResultError(workFailure(err)), nil
	}
	list := make([]toolNowRun, 0, len(runs))
	for _, n := range runs {
		list = append(list, toolNowRunOf(n.Run, n.URL))
	}
	return jsonResult(map[string]any{"runs": list, "reason": reason})
}

// getInvocationWorkTool is the tool that answers "what is this run about": the
// thread the run belongs to and what the runs around it cost.
func getInvocationWorkTool() mcp.Tool {
	return mcp.NewTool("get_invocation_work",
		mcp.WithDescription(tooldesc.Description("get_invocation_work")),
		mcp.WithString("id", mcp.Required(), mcp.Description("The invocation's id, as list_work's runs carry it.")),
		readOnlyHints(),
		mcp.WithOpenWorldHintAnnotation(false),
	)
}

// getInvocationWork answers a tools/call for get_invocation_work.
func (o *observeTools) getInvocationWork(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if refused := requireCredential(ctx); refused != nil {
		return refused, nil
	}
	if o.deps.Work == nil {
		return mcp.NewToolResultError(workFailure(api.ErrHubNotConfigured)), nil
	}
	id := req.GetString("id", "")
	if id == "" {
		return mcp.NewToolResultError(`required argument "id" is missing`), nil
	}

	got, err := o.deps.Work.InvocationWork(ctx, id)
	if err != nil {
		return mcp.NewToolResultError(workFailure(err)), nil
	}
	// The run is in no observed group's work: there is nothing here to say what
	// it was about, which is the honest answer rather than an error.
	if got == nil {
		return mcp.NewToolResultError("not found"), nil
	}
	return jsonResult(map[string]any{
		"item":              detailOf(got.Item),
		"siblingsCostUsd":   costOf(got.SiblingsCostUSD, got.SiblingsCostKnown),
		"siblingsCostKnown": got.SiblingsCostKnown,
	})
}

// observeGetTool reads the observed groups: the stored names, and the warnings
// for the names no agent is visible in for the caller.
func observeGetTool() mcp.Tool {
	return mcp.NewTool("observe_get",
		mcp.WithDescription(tooldesc.Description("observe_get")),
		readOnlyHints(),
	)
}

// observeGet answers a tools/call for observe_get.
func (o *observeTools) observeGet(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if refused := requireCredential(ctx); refused != nil {
		return refused, nil
	}
	if o.deps.Observe == nil {
		return mcp.NewToolResultError("observation is not configured"), nil
	}
	out, err := o.deps.Observe.Get(ctx)
	if err != nil {
		return mcp.NewToolResultError(workFailure(err)), nil
	}
	return jsonResult(out)
}

// observeUpdateTool is the one write of the observation: the whole group list
// replaced, the save the Settings page makes.
func observeUpdateTool() mcp.Tool {
	return mcp.NewTool("observe_update",
		mcp.WithDescription(tooldesc.Description("observe_update")),
		mcp.WithArray("groups", mcp.Required(),
			mcp.Items(map[string]any{"type": "string"}),
			mcp.Description("The whole list of groups to observe. An omitted group stops being observed; an empty list observes nothing."),
		),
		writeHints(true),
	)
}

// observeUpdate answers a tools/call for observe_update.
func (o *observeTools) observeUpdate(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, refused := adminCaller(ctx); refused != nil {
		return refused, nil
	}
	if o.deps.Observe == nil {
		return mcp.NewToolResultError("observation is not configured"), nil
	}
	var groups []string
	if err := decodeArg(req, "groups", &groups); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	out, err := o.deps.Observe.Set(ctx, groups)
	if err != nil {
		return mcp.NewToolResultError(workFailure(err)), nil
	}
	return jsonResult(out)
}

// toolNowRun is one run as list_now lists it: the run's identity and price, and
// the page the thread it works on lives at.
type toolNowRun struct {
	ID        string   `json:"id"`
	Agent     string   `json:"agent"`
	AgentName string   `json:"agentName,omitempty"`
	Role      string   `json:"role"`
	Status    string   `json:"status"`
	Start     string   `json:"start"`
	End       *string  `json:"end"`
	CostUSD   *float64 `json:"costUsd"`
	URL       string   `json:"url"`

	Subject toolSubject `json:"subject"`
}

// toolSubject is the thread a run is about, as list_now names it.
type toolSubject struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
}

// toolNowRunOf reads one run of the now listing into the tool's shape.
func toolNowRunOf(r work.Run, url string) toolNowRun {
	return toolNowRun{
		ID:        r.ID,
		Agent:     r.Agent,
		AgentName: r.AgentName,
		Role:      r.Role,
		Status:    r.Status,
		Start:     formatTime(r.Start),
		End:       formatTimePtr(r.End),
		CostUSD:   costOf(r.CostUSD, r.CostKnown),
		URL:       url,
		Subject: toolSubject{
			Repo:   r.Subject.Repo,
			Number: r.Subject.Number,
			Kind:   string(r.Subject.Kind),
			Title:  r.Subject.Title,
		},
	}
}
