package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"

	// The pure-Go SQLite driver.
	_ "modernc.org/sqlite"
)

// openTest opens the store in a fresh directory and closes it when the test ends.
func openTest(t *testing.T) *Store {
	t.Helper()
	return openTestAt(t, t.TempDir())
}

// openTestAt opens the store in a directory the test already prepared, and
// closes it when the test ends.
func openTestAt(t *testing.T, dir string) *Store {
	t.Helper()

	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open(%q): %v", dir, err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

func TestOpenRefusesNoDir(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Fatal("Open(\"\") succeeded, want a refusal")
	}
}

// TestOpenDropsLegacyInstallsTable is the upgrade path: a database an earlier
// version of the plugin wrote carries an installs table the plugin no longer
// reads. Opening over it starts — the table is dropped on every open, tolerantly
// — and the rows the plugin still owns survive: the event subjects and the
// observed groups.
func TestOpenDropsLegacyInstallsTable(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// Seed a legacy database: the old installs schema with a row in it, plus
	// the two tables this plugin keeps, with rows in both.
	db, err := sql.Open("sqlite", filepath.Join(dir, dbFileName))
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	const legacy = `
CREATE TABLE installs (
	slug          TEXT PRIMARY KEY,
	group_id      TEXT NOT NULL,
	apps          TEXT NOT NULL,
	agents        TEXT NOT NULL,
	humans        TEXT NOT NULL,
	exclude_label TEXT NOT NULL
);
CREATE TABLE event_subjects (
	event_id TEXT PRIMARY KEY,
	data     TEXT NOT NULL,
	read_at  TEXT NOT NULL
);
CREATE TABLE observed_groups (
	name TEXT PRIMARY KEY
);
INSERT INTO installs (slug, group_id, apps, agents, humans, exclude_label)
VALUES ('legacy', 'g-1', '{}', '{}', '[]', '');
INSERT INTO event_subjects (event_id, data, read_at) VALUES ('evt-1', '{"repo":"o/r","number":1,"kind":"issue"}', '2026-10-24T12:34:56Z');
INSERT INTO observed_groups (name) VALUES ('observed');`
	if _, err := db.Exec(legacy); err != nil {
		t.Fatalf("create the legacy schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Opening must succeed, and the legacy table must be gone.
	s := openTestAt(t, dir)
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='installs';`).Scan(&count); err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	if count != 0 {
		t.Errorf("the installs table survived an open, want it dropped")
	}

	// The rows the plugin keeps survive the upgrade.
	subjects, err := s.Subjects(ctx, []string{"evt-1"})
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if len(subjects) != 1 || subjects["evt-1"].Repo != "o/r" {
		t.Errorf("Subjects = %+v, want the seeded subject kept", subjects)
	}
	groups, err := s.ObservedGroups(ctx)
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if want := []string{"observed"}; !reflect.DeepEqual(groups, want) {
		t.Errorf("ObservedGroups = %q, want the seeded group kept", groups)
	}

	// A second open is a no-op: DROP TABLE IF EXISTS tolerates a database
	// that never had the table, or one already dropped.
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	openTestAt(t, dir)
}

// TestReopenKeepsData checks the persistence the store exists for: what one
// handle wrote, the next handle reads back.
func TestReopenKeepsData(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	first := openTestAt(t, dir)
	if err := first.SetObservedGroups(ctx, []string{"observed"}); err != nil {
		t.Fatalf("SetObservedGroups: %v", err)
	}
	if err := first.PutSubjects(ctx, map[string]forge.Subject{
		"evt-1": {Repo: "o/r", Number: 1, Kind: forge.KindIssue},
	}, subjectTime); err != nil {
		t.Fatalf("PutSubjects: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second := openTestAt(t, dir)
	groups, err := second.ObservedGroups(ctx)
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if want := []string{"observed"}; !reflect.DeepEqual(groups, want) {
		t.Errorf("ObservedGroups = %q, want %q", groups, want)
	}
	subjects, err := second.Subjects(ctx, []string{"evt-1"})
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if len(subjects) != 1 {
		t.Errorf("Subjects = %+v, want the seeded subject", subjects)
	}
}

// TestSubjectsTableOnExistingDatabase covers the upgrade path: a database that
// was created before the event_subjects table existed is not recreated — and
// opening it with this code adds the missing table, because the schema runs
// IF NOT EXISTS on every open.
func TestSubjectsTableOnExistingDatabase(t *testing.T) {
	dir := t.TempDir()

	db, err := sql.Open("sqlite", filepath.Join(dir, dbFileName))
	if err != nil {
		t.Fatalf("open pre-subjects database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	s := openTestAt(t, dir)
	ctx := context.Background()

	want := map[string]forge.Subject{"evt-1": {Repo: "o/r", Number: 1, Kind: forge.KindIssue}}
	if err := s.PutSubjects(ctx, want, subjectTime); err != nil {
		t.Fatalf("PutSubjects into a database opened over the old schema: %v", err)
	}
	got, err := s.Subjects(ctx, []string{"evt-1"})
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Subjects returned %+v, want %+v", got, want)
	}
}

// subjectTime is a fixed moment the subject tests read and prune against: a
// date that never moves is the point.
var subjectTime = time.Date(2026, 10, 24, 12, 34, 56, 789000000, time.UTC)

// TestSubjectsRoundTrip is what the subject cache owes the read path: every
// subject put comes back whole, an id never put is absent, and the zero
// subject — an event that names no issue or pull — round-trips as itself.
func TestSubjectsRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	issue := forge.Subject{Repo: "o/r", Number: 1, Kind: forge.KindIssue, Title: "One", Body: "b1"}
	want := map[string]forge.Subject{"evt-1": issue, "evt-2": {}}
	if err := s.PutSubjects(ctx, want, subjectTime); err != nil {
		t.Fatalf("PutSubjects: %v", err)
	}

	got, err := s.Subjects(ctx, []string{"evt-1", "evt-2", "evt-3"})
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Subjects returned %d subjects, want 2: %+v", len(got), got)
	}
	if !reflect.DeepEqual(got["evt-1"], issue) {
		t.Errorf("evt-1 came back as %+v, want %+v", got["evt-1"], issue)
	}
	if back, ok := got["evt-2"]; !ok || back != (forge.Subject{}) {
		t.Errorf("evt-2 came back as %+v (present: %v), want the zero subject", back, ok)
	}
	if _, ok := got["evt-3"]; ok {
		t.Errorf("Subjects returned a subject for an id that was never put: %+v", got["evt-3"])
	}
}

// TestSubjectsChunksLargeLookups covers the chunked IN list: a page of runs can
// name nearly a page of distinct events, and a lookup of far more ids than one
// chunk still has to answer for all of them.
func TestSubjectsChunksLargeLookups(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	const n = 1200
	want := make(map[string]forge.Subject, n)
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("evt-%d", i)
		want[id] = forge.Subject{Repo: "o/r", Number: i, Kind: forge.KindIssue, Title: id}
		ids = append(ids, id)
	}
	if err := s.PutSubjects(ctx, want, subjectTime); err != nil {
		t.Fatalf("PutSubjects: %v", err)
	}

	got, err := s.Subjects(ctx, ids)
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if len(got) != n {
		t.Fatalf("Subjects returned %d subjects, want %d", len(got), n)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Subjects did not return what was put")
	}
}

// TestPruneSubjects is the retention the cache depends on: a subject of an event
// old enough to have fallen out of any page's window is deleted, and a recent one
// survives — and the count names exactly what went.
func TestPruneSubjects(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)
	if err := s.PutSubjects(ctx, map[string]forge.Subject{
		"old": {},
	}, now.Add(-50*24*time.Hour)); err != nil {
		t.Fatalf("PutSubjects(old): %v", err)
	}
	if err := s.PutSubjects(ctx, map[string]forge.Subject{
		"recent": {Repo: "o/r", Number: 1, Kind: forge.KindIssue},
	}, now.Add(-10*24*time.Hour)); err != nil {
		t.Fatalf("PutSubjects(recent): %v", err)
	}

	deleted, err := s.PruneSubjects(ctx, now.Add(-45*24*time.Hour))
	if err != nil {
		t.Fatalf("PruneSubjects: %v", err)
	}
	if deleted != 1 {
		t.Errorf("PruneSubjects deleted %d rows, want 1", deleted)
	}

	got, err := s.Subjects(ctx, []string{"old", "recent"})
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if _, ok := got["old"]; ok {
		t.Errorf("the row read 50 days ago survived a prune at 45 days")
	}
	if _, ok := got["recent"]; !ok {
		t.Errorf("the row read 10 days ago did not survive the prune")
	}
}

// TestObservedGroupsRoundTrip is what the observation half owes the plugin: a
// list saved is a list read, trimmed, deduped and sorted; a save replaces;
// and an empty store answers with an empty list rather than nil.
func TestObservedGroupsRoundTrip(t *testing.T) {
	s := openTestAt(t, t.TempDir())
	ctx := context.Background()

	if err := s.SetObservedGroups(ctx, []string{" beta ", "alpha", "beta", "  ", ""}); err != nil {
		t.Fatalf("SetObservedGroups: %v", err)
	}
	got, err := s.ObservedGroups(ctx)
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if want := []string{"alpha", "beta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ObservedGroups = %q, want %q", got, want)
	}

	// A set replaces: the previous list is gone, not merged into.
	if err := s.SetObservedGroups(ctx, []string{"gamma"}); err != nil {
		t.Fatalf("SetObservedGroups (replace): %v", err)
	}
	got, err = s.ObservedGroups(ctx)
	if err != nil {
		t.Fatalf("ObservedGroups after the replace: %v", err)
	}
	if want := []string{"gamma"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ObservedGroups = %q, want %q", got, want)
	}

	// An empty list clears, and an empty store answers with an empty list
	// rather than nil, which marshals to null.
	if err := s.SetObservedGroups(ctx, nil); err != nil {
		t.Fatalf("SetObservedGroups (clear): %v", err)
	}
	got, err = s.ObservedGroups(ctx)
	if err != nil {
		t.Fatalf("ObservedGroups after clearing: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("ObservedGroups = %#v, want an empty list", got)
	}
}
