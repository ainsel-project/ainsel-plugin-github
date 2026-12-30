package api

import (
	"net/http"

	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
)

// routeMux is the API mux and the routes it was built from. Keeping the routes
// lets the server replace the verifier without wrapping an unknown path in
// authentication: only declared routes are protected.
type routeMux struct {
	routes []Route
	mux    *http.ServeMux
}

// NewAPI builds the plugin's API mux from Routes(): the route list is the one
// source the mount is built from — nothing is mounted that is not in it, and
// nothing in it is missing from the mount. An optional verifier authenticates
// each declared route; a request that matches no route is the mux's own 404.
func NewAPI(routes []Route, verifiers ...*hub.ContextVerifier) http.Handler {
	var verifier *hub.ContextVerifier
	if len(verifiers) > 0 {
		verifier = verifiers[0]
	}
	return newRouteMux(routes, verifier)
}

func newRouteMux(routes []Route, verifier *hub.ContextVerifier) *routeMux {
	mux := http.NewServeMux()
	for _, route := range routes {
		var handler http.Handler = http.HandlerFunc(route.Handler)
		if verifier != nil {
			handler = verifier.Wrap(handler)
		}
		mux.Handle(route.Pattern, handler)
	}
	return &routeMux{routes: routes, mux: mux}
}

func (m *routeMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mux.ServeHTTP(w, r)
}

// WithContextVerifier returns the same route mux with a different caller
// verifier. The server uses this to install the manifest-selected verifier
// without turning an unknown /api path into a 401.
func (m *routeMux) WithContextVerifier(verifier *hub.ContextVerifier) http.Handler {
	return newRouteMux(m.routes, verifier)
}
