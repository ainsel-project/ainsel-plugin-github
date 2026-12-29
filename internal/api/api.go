package api

import "net/http"

// NewAPI builds the plugin's API mux from Routes(): the route list is the one
// source the mount is built from — nothing is mounted that is not in it, and
// nothing in it is missing from the mount. A request that matches no route is
// the mux's own 404.
func NewAPI(routes []Route) http.Handler {
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.HandleFunc(route.Pattern, route.Handler)
	}
	return mux
}
