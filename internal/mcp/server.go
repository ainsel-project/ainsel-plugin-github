// Package mcp is the plugin's MCP endpoint: the tools the plugin offers to the
// callers that reach it, over the MCP streamable-HTTP transport. internal/server
// mounts it at /mcp without a method pattern, so the transport's GET, POST and
// DELETE requests on that one path all reach it.
//
// Every tool here is an API route with the HTTP taken off: the work and
// observation tools each call the same service method their route's handler
// calls, and touch no GitHub — the plugin only observes. The reads go back
// over the hub with the credential the call arrived with; a call without one is
// refused.
//
// The caller is whoever the hub says it is. For pluginApi 1.2 the verified
// X-Ainsel-Context-Token supplies that identity; pre-1.2 requests use the
// legacy X-Ainsel-Context header.
package mcp

import (
	"net/http"

	"github.com/ainsel-project/ainsel-plugin-github/internal/api"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/store"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

// pluginName is the MCP server identity: the plugin id, spelled here rather than
// read from the manifest (only the version comes from there). It has to equal the
// manifest's id, which is also the prefix AInsel puts on tool names — rename the
// plugin, rename this.
const pluginName = "github"

// Deps is what the tools need to answer: the hub the caller is read over, the
// plugin's own store, the read path the work tools answer from, and the
// observed-groups service the observe tools answer from.
//
// Hub may be nil — a plugin started outside the cluster has no hub to ask — and
// Work and Observe may be nil too: the tools are still listed (a tool set that
// depends on configuration is a tool set the hub cannot list) and answer
// "hub not configured" or "observation is not configured" when called.
type Deps struct {
	// Hub is the transport the calling agent is resolved over
	// (GET /api/v1/plugin-context). nil means there is no hub.
	Hub *hub.Transport

	// Store is the plugin's own database: the event-subject cache and the
	// observed groups, read through the services below.
	Store *store.Store

	// Work is the read path the work tools answer from — the same service the
	// API's work routes serve, so a tool and a route cannot disagree about one
	// week. It reads the hub's record of runs as the caller on the context, over
	// the hub the service was built over.
	Work *api.WorkService

	// Observe is the observed-groups service the observe tools answer from — the
	// same one the API's observe routes are built on, so a group set over MCP is
	// a group the work reads observe, with no restart.
	Observe *api.ObserveService
}

// streamableHandler keeps the transport separate from its optional verifier so
// the server can install the manifest-selected verifier without wrapping the
// same request twice.
type streamableHandler struct {
	handler http.Handler
	base    http.Handler
}

func (h *streamableHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.handler.ServeHTTP(w, r)
}

// WithContextVerifier returns the transport wrapped for one verifier.
func (h *streamableHandler) WithContextVerifier(verifier *hub.ContextVerifier) http.Handler {
	if verifier == nil {
		return h.base
	}
	return verifier.Wrap(h.base)
}

// NewHandler builds the MCP endpoint over the streamable-HTTP transport, mounted
// as a plain http.Handler. StateLess mode keeps no session between requests,
// which is what a plugin behind a load balancer needs — any replica can answer
// any request. An optional verifier authenticates the endpoint when it is
// mounted directly; the server normally installs that boundary itself.
//
// Every tool is registered for every caller, whatever kind they turn out to be:
// the hub lists a plugin's tools with its own background request and filters by
// the manifest's mcp.audience itself, so a tool set that appeared only for some
// callers would look to the hub like a plugin with no tools at all.
//
// version is the plugin's version, taken from the parsed manifest, so the
// endpoint reports the same version the manifest and the API do.
func NewHandler(version string, deps Deps, verifiers ...*hub.ContextVerifier) http.Handler {
	s := mcpserver.NewMCPServer(pluginName, version, mcpserver.WithToolCapabilities(false))

	newOperatorTools(deps).register(s)
	newObserveTools(deps).register(s)

	var base http.Handler = mcpserver.NewStreamableHTTPServer(s,
		mcpserver.WithStateLess(true),
		// The hub leaves its headers on the request it proxies, and the
		// transport builds a tool call's context from that request — so the
		// caller, their credential, and the invocation the call belongs to
		// ride along to the tool, where only a context is handed over.
		mcpserver.WithHTTPContextFunc(requestContext),
	)
	handler := base
	if len(verifiers) > 0 && verifiers[0] != nil {
		handler = verifiers[0].Wrap(base)
	}
	return &streamableHandler{handler: handler, base: base}
}
