package main

import (
	"context"
	"sync"
	"testing"
	"time"
)

// recordingPruner is a subjectPruner that records the moment each prune asked for.
type recordingPruner struct {
	mu    sync.Mutex
	calls []time.Time
	err   error
}

func (p *recordingPruner) PruneSubjects(_ context.Context, before time.Time) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, before)
	return 0, p.err
}

func (p *recordingPruner) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

// TestPruneSubjectsPrunesAtStartupAndStops pins the two things the periodic pass owes
// the plugin without waiting a day for a tick: it prunes when the plugin starts, asking
// for what is older than the retention, and it stops when the plugin is told to.
func TestPruneSubjectsPrunesAtStartupAndStops(t *testing.T) {
	pruner := &recordingPruner{}
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})
	go func() {
		pruneSubjects(ctx, pruner)
		close(done)
	}()

	deadline := time.After(2 * time.Second)
	for pruner.count() == 0 {
		select {
		case <-deadline:
			t.Fatal("the startup prune never ran")
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}

	pruner.mu.Lock()
	before := pruner.calls[0]
	pruner.mu.Unlock()
	if age := time.Since(before); age < subjectRetention-time.Minute || age > subjectRetention+time.Minute {
		t.Errorf("startup prune asked for before %v, want about %s ago", before, subjectRetention)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pruneSubjects did not stop when the context was cancelled")
	}
}
