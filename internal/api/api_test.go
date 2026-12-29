package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestAPIRegistersEveryRouteOfRoutes is the mount's one job: the API mux
// registers exactly Routes() — every route of the list answers, and a path the
// list does not name is a 404 rather than falling through to something that was
// only ever the catch-all's.
func TestAPIRegistersEveryRouteOfRoutes(t *testing.T) {
	workSvc := NewWorkService(newSpy(), nil, testTarget, staticGroups{observedGroup})
	h := NewAPI(Routes(workSvc, NewObserveService(observeStore(t), nil)))

	// Every route of the list is registered: with a credential the work read
	// answers, so a registered route is one that answered.
	for _, target := range []string{"/api/now", "/api/work", "/api/observe"} {
		rec := doGet(t, h, target, testCredential)
		if rec.Code == http.StatusNotFound {
			t.Errorf("GET %s answered 404 — the route is in Routes() but not in the mount", target)
		}
	}

	// A path the list does not name is a 404: the catch-all under /api/ is gone.
	rec := doGet(t, h, "/api/nothing", testCredential)
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/nothing answered %d, want 404", rec.Code)
	}
}

// TestProvisioningRoutesAreGone is the removal's contract: the provisioning
// prefixes the mount used to hold are no longer there, so their paths answer
// the mux's 404 — not a provisioning handler, not a fall-through to a work
// read.
func TestProvisioningRoutesAreGone(t *testing.T) {
	workSvc := NewWorkService(newSpy(), nil, testTarget, staticGroups{observedGroup})
	h := NewAPI(Routes(workSvc, NewObserveService(observeStore(t), nil)))

	for _, target := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/setup/installs"},
		{http.MethodGet, "/api/setup/options"},
		{http.MethodPost, "/api/setup/plan"},
		{http.MethodPost, "/api/setup/apply"},
		{http.MethodGet, "/api/settings"},
		{http.MethodPut, "/api/settings"},
		{http.MethodPost, "/api/settings/reconcile"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(target.method, target.path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s served %d, want 404 (body %q)", target.method, target.path, rec.Code, rec.Body.String())
		}
	}
}
