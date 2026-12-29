package hub

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

// A Fake stands in for the hub in this plugin's tests, so a test of the read path or
// the API can assert on the hub calls the code under test would have made without
// running a hub. These are the checks the plugin's own tests rely on it holding to.

func newFake() *Fake {
	return &Fake{
		Agents: []Ref{{ID: "a-dd63ebe8", Name: "gh-refiner", GroupName: "observed"}},
		SeedRuns: []work.Run{
			{ID: "inv-1", Agent: "a-seed", Connector: "c-1", Start: time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC),
				Subject: forge.Subject{Repo: "org/apps", Number: 7, Kind: forge.KindIssue}},
			{ID: "inv-2", Agent: "a-seed", Connector: "c-2", Start: time.Date(2026, 10, 22, 11, 0, 0, 0, time.UTC),
				Subject: forge.Subject{Repo: "org/apps", Number: 3, Kind: forge.KindPull}},
		},
	}
}

// TestFakeAnswersSeededLists checks the lists the read path reads come back as
// seeded, in the shape the real hub's answer arrives in.
func TestFakeAnswersSeededLists(t *testing.T) {
	f := newFake()

	agents, err := f.ListAgents(context.Background())
	if err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	if len(agents) != 1 || agents[0].ID != "a-dd63ebe8" || agents[0].GroupName != "observed" {
		t.Errorf("agents = %+v, want the seeded agent with its group name", agents)
	}
}

// TestFakeRunsNameOnlyTheAskedAgents checks the filter the fake applies to its seed:
// a test of the work list proves that the runs of an agent nobody asked for do not
// show.
func TestFakeRunsNameOnlyTheAskedAgents(t *testing.T) {
	f := newFake()
	ctx := context.Background()

	runs, err := f.Runs(ctx, RunsQuery{Agents: []string{"a-seed"}})
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want both of a-seed's", runs)
	}

	// An agent the seed has no runs for answers with nothing.
	if got, err := f.Runs(ctx, RunsQuery{Agents: []string{"a-other"}}); err != nil || len(got) != 0 {
		t.Errorf("Runs for another agent = %+v, %v, want no runs", got, err)
	}

	// Naming no agent names no work: this is the call that must never fall back to
	// "everything the hub has".
	if got, err := f.Runs(ctx, RunsQuery{}); err != nil || len(got) != 0 {
		t.Errorf("Runs with no agent ids = %+v, %v, want no runs", got, err)
	}
}

// TestFakeRunsFilterBySince checks the window the fake applies to its seed: a test that
// asks for runs since a moment gets the runs from that moment on, and not the older ones
// it would have had to page past on a real hub. A zero since is the whole history.
func TestFakeRunsFilterBySince(t *testing.T) {
	f := newFake()
	ctx := context.Background()
	boundary := time.Date(2026, 10, 22, 11, 0, 0, 0, time.UTC)

	// Start == since still counts as since then: the boundary belongs to the answer.
	if got, err := f.Runs(ctx, RunsQuery{Agents: []string{"a-seed"}, Since: boundary}); err != nil || len(got) != 1 || got[0].ID != "inv-2" {
		t.Errorf("Runs since the boundary = %+v, %v, want only inv-2 (Start == since is kept)", got, err)
	}

	if got, err := f.Runs(ctx, RunsQuery{Agents: []string{"a-seed"}, Since: boundary.Add(time.Hour)}); err != nil || len(got) != 0 {
		t.Errorf("Runs after every seed = %+v, %v, want no runs", got, err)
	}

	if got, err := f.Runs(ctx, RunsQuery{Agents: []string{"a-seed"}}); err != nil || len(got) != 2 {
		t.Errorf("Runs with a zero since = %+v, %v, want both (no window asked)", got, err)
	}
}

// TestFakeRunsAreCopiesNotTheFixture checks that what a caller got back is not the
// fake's fixture: a test that tampers with an answer must not write through to the
// seed the next read answers from.
func TestFakeRunsAreCopiesNotTheFixture(t *testing.T) {
	f := newFake()

	first, err := f.Runs(context.Background(), RunsQuery{Agents: []string{"a-seed"}})
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("runs = %+v, want both", first)
	}
	first[0] = work.Run{ID: "tampered"}

	again, err := f.Runs(context.Background(), RunsQuery{Agents: []string{"a-seed"}})
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if again[0].ID != "inv-1" {
		t.Errorf("second Runs = %+v, want the fixture intact", again)
	}
	// reflect on the seed itself, not on the fake's answer, to be sure nothing wrote
	// through the slice the caller got.
	if !reflect.DeepEqual(f.SeedRuns[0].ID, "inv-1") {
		t.Errorf("seed = %q, want inv-1", f.SeedRuns[0].ID)
	}
}

// TestFakeRecordsCallsInOrder checks the shape a flow test asserts on: the calls in the
// order they were made.
func TestFakeRecordsCallsInOrder(t *testing.T) {
	f := newFake()
	ctx := context.Background()

	if _, err := f.ListAgents(ctx); err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	if _, err := f.Runs(ctx, RunsQuery{Agents: []string{"a-seed"}}); err != nil {
		t.Fatalf("Runs: %v", err)
	}

	want := []string{"ListAgents", "Runs"}
	if got := f.Calls; !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}
