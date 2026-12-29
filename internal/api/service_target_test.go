// service_target_test.go pins that every page a caller is shown is on the one GitHub
// the plugin is configured for: the links are built from the chart's target for every
// run — there is no per-run or per-group override any more.

package api

import (
	"context"
	"strings"
	"testing"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
)

// TestLinksUseConfiguredTarget is review focus 6: a GHES target builds every link on
// its host, and a cloud target on github.com — whichever group the run came through,
// and neither link depends on anything the run carries.
func TestLinksUseConfiguredTarget(t *testing.T) {
	t.Run("enterprise", func(t *testing.T) {
		target := forge.Target{Kind: forge.TargetEnterprise, Host: "https://ghe.configured.test/"}
		svc := NewWorkService(newSpy(), nil, target, staticGroups{observedGroup})

		groups, _, err := svc.Work(context.Background(), Filter{})
		if err != nil {
			t.Fatalf("Work: %v", err)
		}
		if len(groups) == 0 {
			t.Fatal("Work returned no groups")
		}
		for _, g := range groups {
			if !strings.HasPrefix(g.URL, "https://ghe.configured.test/") {
				t.Errorf("repository URL = %q, want it on the configured host", g.URL)
			}
			for _, it := range readingOrder(g.Items) {
				if !strings.HasPrefix(it.URL, "https://ghe.configured.test/") {
					t.Errorf("item #%d URL = %q, want it on the configured host", it.Subject.Number, it.URL)
				}
			}
		}

		now, _, err := svc.Now(context.Background())
		if err != nil {
			t.Fatalf("Now: %v", err)
		}
		if len(now) == 0 {
			t.Fatal("Now returned no runs")
		}
		for _, r := range now {
			if !strings.HasPrefix(r.URL, "https://ghe.configured.test/") {
				t.Errorf("now run %s URL = %q, want it on the configured host", r.Run.ID, r.URL)
			}
			if r.IssueURL != "" && !strings.HasPrefix(r.IssueURL, "https://ghe.configured.test/") {
				t.Errorf("now run %s issue URL = %q, want it on the configured host", r.Run.ID, r.IssueURL)
			}
		}
	})

	t.Run("cloud", func(t *testing.T) {
		svc := NewWorkService(newSpy(), nil, forge.Target{Kind: forge.TargetCloud}, staticGroups{observedGroup})

		groups, _, err := svc.Work(context.Background(), Filter{})
		if err != nil {
			t.Fatalf("Work: %v", err)
		}
		for _, g := range groups {
			if !strings.HasPrefix(g.URL, "https://github.com/") {
				t.Errorf("repository URL = %q, want it on github.com", g.URL)
			}
		}
	})
}
