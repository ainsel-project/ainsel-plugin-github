package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

// ObserveStore is the half of the install store the observed groups live in: the
// names read on every request and replaced on every save.
type ObserveStore interface {
	ObservedGroups(ctx context.Context) ([]string, error)
	SetObservedGroups(ctx context.Context, names []string) error
}

// ObserveService answers the plugin's two questions about the groups it observes:
// which ones there are, and what a save of the list should warn about. The work
// read path asks the same group source these routes write, so a group saved here
// is a group read there without a restart.
//
// Which agents a group holds is answered per caller: the hub's agent list is read
// with the caller's own credential, and a group the caller may not read names no
// agent in that answer — the same rule that keeps an unreadable group's runs off
// a work page keeps its emptiness out of the warnings here.
type ObserveService struct {
	// store is where the observed group names live. Required: without it there
	// is no list to read or write.
	store ObserveStore

	// hub is the hub to read the caller's agent list with, or nil when there is
	// no hub to read from. A save still happens without one; it just carries no
	// warnings, because nothing can say whether any agent is visible.
	hub hub.Client
}

// NewObserveService builds the observed-groups service over the store the names
// live in and the hub the visibility check is read through.
func NewObserveService(store ObserveStore, h hub.Client) *ObserveService {
	return &ObserveService{store: store, hub: h}
}

// ObserveAnswer is the answer both routes and the MCP tools give: the stored
// groups, sorted and complete, and a warning for each stored group that holds no
// agent the caller can see.
type ObserveAnswer struct {
	Groups   []string `json:"groups"`
	Warnings []string `json:"warnings"`
}

// Get returns the observed groups with the warnings for the caller: every
// stored group no agent in the caller's own agent list lives in.
func (s *ObserveService) Get(ctx context.Context) (ObserveAnswer, error) {
	names, err := s.store.ObservedGroups(ctx)
	if err != nil {
		return ObserveAnswer{}, fmt.Errorf("%w: %w", errGroups, err)
	}
	warnings, err := s.warnings(ctx, names)
	if err != nil {
		return ObserveAnswer{}, err
	}
	return ObserveAnswer{Groups: names, Warnings: warnings}, nil
}

// Set replaces the observed groups with the given names — a save is the whole
// list, not an addition to it — and answers with what was stored and the
// warnings for the caller.
func (s *ObserveService) Set(ctx context.Context, names []string) (ObserveAnswer, error) {
	if err := s.store.SetObservedGroups(ctx, names); err != nil {
		return ObserveAnswer{}, fmt.Errorf("%w: %w", errGroups, err)
	}
	return s.Get(ctx)
}

// warnings names the stored groups that hold no agent the caller can see. With
// no hub to read the agent list there is nothing to compare against, and the
// answer carries no warnings rather than a warning for every group.
func (s *ObserveService) warnings(ctx context.Context, names []string) ([]string, error) {
	warnings := []string{}
	if s.hub == nil || len(names) == 0 {
		return warnings, nil
	}

	agents, err := s.hub.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, agent := range agents {
		if agent.GroupName != "" {
			live[agent.GroupName] = true
		}
	}
	for _, name := range names {
		if !live[name] {
			warnings = append(warnings, fmt.Sprintf("no agents in %q are visible to you — check the name, or that you may read the group", name))
		}
	}
	return warnings, nil
}

// NewObserve serves the two routes the observed groups are set through: the read
// of the current list, and the save that replaces it — the observe half of
// Routes(), mounted as a handler of its own.
//
// The read is any caller's with a credential — the list is the plugin's own
// configuration, and the warnings in it are read as the caller, so an admin sees
// the groups an admin can vouch for and the same list carries the warnings that
// caller can act on. The save is an admin's alone, behind the same admin check
// every write route runs: the list decides what the plugin shows everyone.
func NewObserve(svc *ObserveService) http.Handler {
	mux := http.NewServeMux()
	for _, route := range Routes(nil, svc) {
		if route.Pattern == "GET /api/observe" || route.Pattern == "PUT /api/observe" {
			mux.HandleFunc(route.Pattern, route.Handler)
		}
	}
	return mux
}

// decodeJSONBody reads a request body into out.
func decodeJSONBody(r *http.Request, out any) error {
	return json.NewDecoder(r.Body).Decode(out)
}
