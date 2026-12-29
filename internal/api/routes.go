package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

// Route is one API route as Routes() carries it: the pattern the mux matches it
// on and the handler that answers it. Routes() is the one place the plugin's API
// routes are written, and the API mux registers exactly this list — nothing is
// mounted that is not here, and nothing here is missing from the mount.
type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

// Routes lists the plugin's API routes with their handlers: the work reads, and
// the observed-groups read and save. Every route here has an MCP tool that calls
// the same service method the route's handler calls (enforced by the parity
// test in internal/mcp) — the route and the tool are two doors onto one answer,
// never two answers.
//
// The provisioning routes (the wizard's /api/setup/* and the Settings page's
// /api/settings) are registered by their own code, not here; they leave the
// plugin with the removal that takes the wizard out.
func Routes(work *WorkService, observe *ObserveService) []Route {
	nowHandler := func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, func(ctx context.Context) (any, error) {
			since, err := parseSince(r)
			if err != nil {
				return nil, err
			}
			runs, reason, err := work.activeSince(ctx, since)
			if err != nil {
				return nil, err
			}
			views := make([]runView, 0, len(runs))
			for _, run := range runs {
				views = append(views, nowRunToView(run))
			}
			return nowResponse{Runs: views, Reason: reason}, nil
		})
	}

	workListHandler := func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, func(ctx context.Context) (any, error) {
			since, err := parseSince(r)
			if err != nil {
				return nil, err
			}
			query := r.URL.Query()
			groups, reason, err := work.Work(ctx, Filter{
				Repo:  query.Get("repo"),
				Agent: query.Get("agent"),
				Since: since,
			})
			if err != nil {
				return nil, err
			}
			return workResponse{Repos: reposToViews(groups), Reason: reason}, nil
		})
	}

	// GitHub's own pages are addressable by owner and repository separately, and
	// the route is written the way GitHub's URLs are so the console can build one
	// from the same two path segments it got the link from.
	workItemHandler := func(w http.ResponseWriter, r *http.Request) {
		repo := r.PathValue("owner") + "/" + r.PathValue("repo")

		serve(w, r, func(ctx context.Context) (any, error) {
			number, err := strconv.Atoi(r.PathValue("number"))
			if err != nil || number <= 0 {
				return nil, badRequest("invalid item number")
			}
			item, err := work.Item(ctx, repo, number)
			if err != nil {
				return nil, err
			}
			if item == nil {
				return nil, notFound("no such work item")
			}
			return itemResponse{Item: itemToView(*item)}, nil
		})
	}

	invocationWorkHandler := func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")

		serve(w, r, func(ctx context.Context) (any, error) {
			got, err := work.InvocationWork(ctx, id)
			if err != nil {
				return nil, err
			}
			if got == nil {
				return nil, notFound("no such invocation")
			}
			return invocationResponse{
				Item:              itemToView(got.Item),
				SiblingsCostUSD:   money(got.SiblingsCostUSD, got.SiblingsCostKnown),
				SiblingsCostKnown: got.SiblingsCostKnown,
			}, nil
		})
	}

	observeGetHandler := func(w http.ResponseWriter, r *http.Request) {
		serve(w, r, func(ctx context.Context) (any, error) {
			return observe.Get(ctx)
		})
	}

	observeUpdateHandler := func(w http.ResponseWriter, r *http.Request) {
		adminGate(w, r, func(ctx context.Context, _ *hub.Caller) error {
			var body struct {
				Groups []string `json:"groups"`
			}
			if err := decodeJSONBody(r, &body); err != nil {
				return badRequest("invalid body")
			}
			answer, err := observe.Set(ctx, body.Groups)
			if err != nil {
				// writeFailure already gives the observed-groups failure and
				// the hub's answers the same words the work routes give them.
				writeFailure(w, err)
				return nil
			}
			writeJSON(w, http.StatusOK, answer)
			return nil
		})
	}

	return []Route{
		{"GET /api/now", nowHandler},
		{"GET /api/work", workListHandler},
		{"GET /api/work/{owner}/{repo}/{number}", workItemHandler},
		{"GET /api/invocations/{id}/work", invocationWorkHandler},
		{"GET /api/observe", observeGetHandler},
		{"PUT /api/observe", observeUpdateHandler},
	}
}
