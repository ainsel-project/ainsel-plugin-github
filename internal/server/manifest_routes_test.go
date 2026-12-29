package server

import (
	"maps"
	"slices"
	"strings"
	"testing"

	github "github.com/ainsel-project/ainsel-plugin-github"
	"github.com/ainsel-project/ainsel-plugin-github/internal/manifest"
)

// routes builds a manifest that declares the paths New mounts, with one field
// left for a test to break.
func routes(apiBase, mcpPath, uiEntry string) *manifest.Manifest {
	m := &manifest.Manifest{ID: "github", DisplayName: "GitHub", Version: "0.1.0", PluginAPI: "1.1"}
	if apiBase != "" {
		m.API = &manifest.APISpec{BasePath: apiBase}
	}
	if mcpPath != "" {
		m.MCP = &manifest.MCPSpec{Path: mcpPath}
	}
	if uiEntry != "" {
		m.UI = &manifest.UISpec{Entry: uiEntry}
	}
	return m
}

// TestShippedManifestPermissions pins the permissions the plugin asks its admin to
// grant: exactly the three its hub calls use, and nothing else. Each entry is a
// ceiling the hub holds the plugin to, and each one maps a call site in
// internal/hub to the hub's own plugin route gate: invocations:read covers the
// GET /api/v1/invocations listing and the /api/v1/events/{id} reads, the runs;
// observability:read the token metrics; agents:read the agent list the observed
// groups filter. Every read is made as the caller whose credential the hub
// forwarded, so no write permission is on the list: there is no write to gate.
func TestShippedManifestPermissions(t *testing.T) {
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		t.Fatalf("parse embedded manifest: %v", err)
	}

	want := []string{
		"invocations:read",
		"observability:read",
		"agents:read",
	}
	if !slices.Equal(m.Permissions, want) {
		t.Errorf("permissions = %v, want exactly %v", m.Permissions, want)
	}
}

// TestShippedManifestPages pins the navigation the console renders from the
// manifest: exactly the three observation pages. The setup page is the one
// absence worth naming — the wizard behind it is gone, and a manifest entry
// for it would navigate to a route the bundle does not export.
func TestShippedManifestPages(t *testing.T) {
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		t.Fatalf("parse embedded manifest: %v", err)
	}
	if m.UI == nil {
		t.Fatal("manifest has no ui spec, want pages to be set")
	}

	var paths []string
	for _, page := range m.UI.Pages {
		paths = append(paths, page.Path)
	}
	wantPaths := []string{"/now", "/work", "/settings"}
	if !slices.Equal(paths, wantPaths) {
		t.Errorf("page paths = %v, want exactly %v", paths, wantPaths)
	}
}

// TestShippedManifestAudience pins who may see and call each MCP tool: the five
// reads are open to agents and operators alike, and the one write — the
// observed-groups update — is operator-only, the same split the PUT route's
// admin check makes. The map is the whole tool set: a tool the endpoint lists
// without an entry here defaults to "both", which for a write is the wrong
// default to leave implicit.
func TestShippedManifestAudience(t *testing.T) {
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		t.Fatalf("parse embedded manifest: %v", err)
	}
	if m.MCP == nil {
		t.Fatal("manifest has no mcp spec, want audience to be set")
	}

	want := map[string]string{
		"list_now":            "both",
		"list_work":           "both",
		"get_work_item":       "both",
		"get_invocation_work": "both",
		"observe_get":         "both",
		"observe_update":      "operator",
	}
	if !maps.Equal(m.MCP.Audience, want) {
		t.Errorf("audience = %v, want exactly %v", m.MCP.Audience, want)
	}
}

// TestShippedManifestHasNoSkills pins the absence: the plugin contributes no
// skill of its own — its users use github-mcp-server with their own tokens —
// so a manifest entry here would register a skill the plugin never serves.
func TestShippedManifestHasNoSkills(t *testing.T) {
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		t.Fatalf("parse embedded manifest: %v", err)
	}
	if len(m.Skills) != 0 {
		t.Errorf("skills = %v, want none", m.Skills)
	}
}

// TestCheckManifestRoutes pins the startup cross-check: the manifest is what the
// hub proxies by, the mounts are what the binary serves, and a manifest that
// renames a path without the route moving produces a plugin that looks healthy
// and answers nothing. Every mismatch has to say which side to fix.
func TestCheckManifestRoutes(t *testing.T) {
	tests := []struct {
		name       string
		m          *manifest.Manifest
		wantErr    string // substring of the joined error; "" means no error wanted
		wantAbsent string // substring that must NOT appear in the error
	}{
		{
			name: "all three match the mounts",
			m:    routes("/api", "/mcp", "/ui/index.js"),
		},
		{
			name:       "api.basePath renamed",
			m:          routes("/apis", "/mcp", "/ui/index.js"),
			wantErr:    `api.basePath is "/apis"`,
			wantAbsent: "mcp.path",
		},
		{
			name:    "api section missing",
			m:       routes("", "/mcp", "/ui/index.js"),
			wantErr: `api.basePath`,
		},
		{
			name:    "mcp.path renamed",
			m:       routes("/api", "/mcp/v2", "/ui/index.js"),
			wantErr: `mcp.path is "/mcp/v2"`,
		},
		{
			name:    "mcp section missing",
			m:       routes("/api", "", "/ui/index.js"),
			wantErr: `mcp.path`,
		},
		{
			name:    "ui.entry outside the served prefix",
			m:       routes("/api", "/mcp", "/plugins/github/index.js"),
			wantErr: `ui.entry is "/plugins/github/index.js"`,
		},
		{
			name:    "ui.entry is the bare prefix",
			m:       routes("/api", "/mcp", "/ui"),
			wantErr: `ui.entry is "/ui"`,
		},
		{
			name:    "ui section missing",
			m:       routes("/api", "/mcp", ""),
			wantErr: `ui.entry`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckManifestRoutes(tt.m)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("CheckManifestRoutes = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("CheckManifestRoutes = nil, want an error mentioning %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to mention %q", err, tt.wantErr)
			}
			// A mismatch must not drag the other checks' wording along, or the
			// message stops telling the author which line to edit.
			if tt.wantAbsent != "" && strings.Contains(err.Error(), tt.wantAbsent) {
				t.Errorf("error = %v, should not mention %q", err, tt.wantAbsent)
			}
		})
	}

	t.Run("two mismatches are both reported", func(t *testing.T) {
		// Both problems at once, so a copier who renamed two paths fixes both on
		// the first run instead of one per restart.
		err := CheckManifestRoutes(routes("/apis", "/mcp/v2", "/ui/index.js"))
		if err == nil {
			t.Fatal("CheckManifestRoutes = nil, want both mismatches")
		}
		for _, want := range []string{`api.basePath is "/apis"`, `mcp.path is "/mcp/v2"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want it to mention %q", err, want)
			}
		}
	})

}

// TestCheckManifestRoutesShippedManifest runs the check against the manifest the
// plugin actually ships and embeds: it is the example every copy starts
// from, so it has to pass the check its own server applies.
func TestCheckManifestRoutesShippedManifest(t *testing.T) {
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		t.Fatalf("parse embedded manifest: %v", err)
	}
	if err := CheckManifestRoutes(m); err != nil {
		t.Errorf("the shipped manifest fails its own route check: %v", err)
	}
}

// TestShippedManifestIsValid checks the manifest the plugin ships with
// against the platform rules: it must parse, identify itself as the
// github plugin, target a plugin API the host accepts, name the component
// its page renders, and fill a known slot.
func TestShippedManifestIsValid(t *testing.T) {
	m, err := manifest.Parse(github.ManifestJSON)
	if err != nil {
		t.Fatalf("Parse(shipped manifest) = error, want none: %v", err)
	}
	if m.ID != "github" {
		t.Errorf("manifest ID = %q, want %q", m.ID, "github")
	}
	ok, err := manifest.Compatible(m.PluginAPI, manifest.HostAPIVersion)
	if err != nil {
		t.Fatalf("Compatible(%q, %q) = error, want none: %v", m.PluginAPI, manifest.HostAPIVersion, err)
	}
	if !ok {
		t.Errorf("Compatible(%q, %q) = false, want true", m.PluginAPI, manifest.HostAPIVersion)
	}
	if m.UI == nil {
		t.Fatal("manifest has no ui spec, want pages and slots to be set")
	}
	// The console imports the bundle once and resolves each page by the name in
	// ui.pages[].component, so the page has to name an export the bundle has.
	var page *manifest.Page
	for i := range m.UI.Pages {
		if m.UI.Pages[i].Path == "/now" {
			page = &m.UI.Pages[i]
		}
	}
	if page == nil {
		t.Fatalf("manifest has no page at path %q: %+v", "/now", m.UI.Pages)
	}
	if page.Component != "LivePage" {
		t.Errorf(`page "/now" component = %q, want "LivePage"`, page.Component)
	}
	// The plugin owns its pages and nothing on the console's own ones.
	if len(m.UI.Slots) != 0 {
		t.Errorf("ui.slots = %v, want none", m.UI.Slots)
	}
}

// TestShippedManifestRejectsUnknownField checks that the shipped manifest is
// still parsed strictly: a key the schema does not know about must be rejected,
// not silently dropped.
func TestShippedManifestRejectsUnknownField(t *testing.T) {
	// Take the shipped manifest and append an "extra" member before the
	// closing brace.
	body := strings.TrimSpace(string(github.ManifestJSON))
	if !strings.HasSuffix(body, "}") {
		t.Fatalf("shipped manifest does not end with '}': %q", body)
	}
	data := strings.TrimSuffix(body, "}") + `,"extra":1}`

	_, err := manifest.Parse([]byte(data))
	if err == nil {
		t.Fatal("Parse(manifest with unknown field) = nil error, want rejection")
	}
	if !strings.Contains(err.Error(), "unknown field") {
		t.Errorf("Parse error = %v, want it to contain %q", err, "unknown field")
	}
}
