package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/store"
)

// The observed-groups store the routes are built over: a real store in a
// temporary directory, so a save here is a read there the way it is in the
// plugin.
func observeStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// observeRequest is a PUT to /api/observe with the given credential, caller and
// body: the save as the hub proxy would deliver it.
func observePut(t *testing.T, h http.Handler, credential string, caller *hub.Caller, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPut, "/api/observe", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if credential != "" {
		req.Header.Set("X-Ainsel-Credential", credential)
	}
	if caller != nil {
		raw, err := json.Marshal(caller)
		if err != nil {
			t.Fatalf("encode the caller: %v", err)
		}
		req.Header.Set("X-Ainsel-Context", base64.RawURLEncoding.EncodeToString(raw))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// observeAdmin is the admin caller the save's gate lets through.
func observeAdmin() *hub.Caller {
	return &hub.Caller{Kind: "user", Sub: "u-1", IsAdmin: true}
}

// decodedObserve reads an observe answer.
func decodedObserve(t *testing.T, rec *httptest.ResponseRecorder) ObserveAnswer {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var out ObserveAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body is not JSON: %v (%q)", err, rec.Body.String())
	}
	return out
}

// TestGetObserve is the read's contract: the stored groups and a warning for
// each one no agent in the caller's own agent list lives in — a group that
// holds agents for this caller is answered without a warning.
func TestGetObserve(t *testing.T) {
	st := observeStore(t)
	spy := &spyClient{Fake: &hub.Fake{Agents: fixtureAgents()}}
	if err := st.SetObservedGroups(t.Context(), []string{observedGroup, "g-unknown"}); err != nil {
		t.Fatalf("seed the store: %v", err)
	}
	h := NewObserve(NewObserveService(st, spy))

	rec := doGet(t, h, "/api/observe", testCredential)
	got := decodedObserve(t, rec)
	if !sameStrings(got.Groups, []string{observedGroup, "g-unknown"}) {
		t.Errorf("groups = %q, want the stored ones sorted", got.Groups)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "g-unknown") {
		t.Errorf("warnings = %q, want exactly the unknown group named", got.Warnings)
	}

	// A request with no credential is refused rather than answered from the
	// plugin's own identity, like every route here.
	rec = doGet(t, h, "/api/observe", "")
	wantError(t, rec, http.StatusUnauthorized, "missing credential")
}

// TestPutObserveRequiresAdmin: the save decides what the plugin shows everyone,
// so it is an admin's alone — the same admin check every write route runs. A
// refused save stores nothing.
func TestPutObserveRequiresAdmin(t *testing.T) {
	st := observeStore(t)
	spy := &spyClient{Fake: &hub.Fake{Agents: fixtureAgents()}}
	h := NewObserve(NewObserveService(st, spy))

	notAdmin := observeAdmin()
	notAdmin.IsAdmin = false
	rec := observePut(t, h, testCredential, notAdmin, `{"groups":["g-sneak"]}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (body %q)", rec.Code, rec.Body.String())
	}
	rec = observePut(t, h, "", observeAdmin(), `{"groups":["g-sneak"]}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %q)", rec.Code, rec.Body.String())
	}
	stored, err := st.ObservedGroups(t.Context())
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if len(stored) != 0 {
		t.Errorf("a refused save stored %q", stored)
	}
}

// TestPutObserveWarnsForGroupWithoutAgents: unknown names are stored and
// answered with warnings — the save happens, and the warning says which group
// shows no agent to this caller.
func TestPutObserveWarnsForGroupWithoutAgents(t *testing.T) {
	st := observeStore(t)
	spy := &spyClient{Fake: &hub.Fake{Agents: fixtureAgents()}}
	h := NewObserve(NewObserveService(st, spy))

	rec := observePut(t, h, testCredential, observeAdmin(), `{"groups":["`+observedGroup+`","g-missing"]}`)
	got := decodedObserve(t, rec)
	if !sameStrings(got.Groups, []string{"g-missing", observedGroup}) {
		t.Fatalf("groups = %q, want both stored", got.Groups)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "g-missing") {
		t.Errorf("warnings = %q, want the group without agents named once", got.Warnings)
	}
	stored, err := st.ObservedGroups(t.Context())
	if err != nil {
		t.Fatalf("ObservedGroups: %v", err)
	}
	if !sameStrings(stored, []string{"g-missing", observedGroup}) {
		t.Errorf("stored = %q, want both", stored)
	}
}

// TestPutThenWorkUsesNewGroups is the point of the whole loop: the store the
// routes write is the source the work service reads, so a group saved over the
// API is a group observed by the next work read, with no restart.
func TestPutThenWorkUsesNewGroups(t *testing.T) {
	st := observeStore(t)
	spy := &spyClient{Fake: &hub.Fake{SeedRuns: fixtureRuns(), Agents: fixtureAgents()}}
	workSvc := NewWorkService(spy, nil, testTarget, st)

	h := NewObserve(NewObserveService(st, spy))
	rec := observePut(t, h, testCredential, observeAdmin(), `{"groups":["`+observedGroup+`"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}

	groups, reason, err := workSvc.Work(t.Context(), Filter{})
	if err != nil || reason != "" {
		t.Fatalf("Work: %v (reason %q)", err, reason)
	}
	if len(groups) == 0 {
		t.Errorf("work answered no repositories after the group was saved")
	}
}
