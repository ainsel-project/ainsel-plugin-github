package hub

import (
	"context"
	"sync"

	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

var _ Client = (*Fake)(nil)

// Fake is a Client that answers from what a test seeded and writes down what it was
// asked to do, so a test of the setup flow or the API can assert on the calls the hub
// would have received without running a hub.
//
// Seeds are read by the List methods and are meant to be set before the fake is handed
// to anything; the records of what was created are separate, so what a test seeded and
// what the code under test created never mix in one list. Both are read and written
// under a mutex, which is what makes the fake safe when the code under test calls the
// hub from more than one goroutine — read the records once those calls have returned.
//
// A created resource gets a synthetic id (p-1, a-1, c-2, …) and the name the caller
// gave it, because a caller that creates an agent and then wires a trigger to it needs
// an id to wire.
type Fake struct {
	// SeedRuns is what Runs answers with. It cannot be named Runs: the method of
	// that name owns the name.
	SeedRuns []work.Run

	// RunsQueries records the query every Runs call was asked with, in order, so a
	// test can assert on what the caller read rather than only on what it got back.
	RunsQueries []RunsQuery

	// Agents is what ListAgents returns: the agents the caller can see, each with
	// the group it lives in by name.
	Agents []Ref

	// Calls names every method that was called, in order, the lists included.
	Calls []string

	mu sync.Mutex
}

// Runs answers with the seeded runs whose agent the caller named and whose start
// falls in the caller's window — Start at or after since, with a zero since asking for
// the whole history. The filter is not decoration: it is what makes a test of the work
// list prove that the runs of an agent nobody asked for do not show. Naming no agent
// answers with nothing, as the real client does — there is no set to read, and
// "everything the hub has" is not the same answer. A run's Agent is the agent id the
// query names. Costs names whether the real client reads the metrics endpoint: a
// seeded run carries its own cost either way.
func (f *Fake) Runs(_ context.Context, q RunsQuery) ([]work.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("Runs")
	f.RunsQueries = append(f.RunsQueries, q)

	if len(q.Agents) == 0 {
		return nil, nil
	}

	want := make(map[string]bool, len(q.Agents))
	for _, id := range q.Agents {
		want[id] = true
	}
	var out []work.Run
	for _, run := range f.SeedRuns {
		if !want[run.Agent] {
			continue
		}
		if !q.Since.IsZero() && run.Start.Before(q.Since) {
			continue
		}
		out = append(out, run)
	}
	return out, nil
}

// ListAgents answers with the seeded agents, copies of them: a test's fixture list
// is not the fake's to mutate.
func (f *Fake) ListAgents(_ context.Context) ([]Ref, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("ListAgents")
	return refsOf(f.Agents), nil
}

// record names one call in the ordered log.
func (f *Fake) record(method string) {
	f.Calls = append(f.Calls, method)
}

// refsOf copies a seed list, so a caller cannot mutate the fake's fixture.
func refsOf(in []Ref) []Ref {
	out := make([]Ref, len(in))
	copy(out, in)
	return out
}
