package forge

import "testing"

// TestTargetBases walks the ways an install points at its GitHub. One install
// talks to one GitHub, and the two ways that reads as "cloud" or as
// "enterprise" + a host; the host in turn is written as the chart's value gives
// it (a bare host) or as an admin pastes it (a full URL, trailing slash and
// all). Every API call and every link the plugin shows is built from these two
// bases, so a wrong one here is a plugin that calls the wrong GitHub or links
// the wrong page.
func TestTargetBases(t *testing.T) {
	tests := []struct {
		name    string
		target  Target
		web     string
		apiBase string
	}{
		{
			name:    "cloud",
			target:  Target{Kind: "cloud"},
			web:     "https://github.com",
			apiBase: "https://api.github.com/",
		},
		{
			// A host written the way the chart's value names it: no scheme.
			name:    "enterprise host",
			target:  Target{Kind: "enterprise", Host: "ghe.example.com"},
			web:     "https://ghe.example.com",
			apiBase: "https://ghe.example.com/api/v3/",
		},
		{
			// The same host as an admin writes it, with scheme and trailing
			// slash: the same two bases, no doubled slash anywhere.
			name:    "enterprise host written as a URL",
			target:  Target{Kind: "enterprise", Host: "https://ghe.example.com/"},
			web:     "https://ghe.example.com",
			apiBase: "https://ghe.example.com/api/v3/",
		},
		{
			// An unset kind is the chart's default: the public GitHub.
			name:    "no kind",
			target:  Target{},
			web:     "https://github.com",
			apiBase: "https://api.github.com/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.target.WebBase(); got != tt.web {
				t.Errorf("WebBase() = %q, want %q", got, tt.web)
			}
			if got := tt.target.APIBase(); got != tt.apiBase {
				t.Errorf("APIBase() = %q, want %q", got, tt.apiBase)
			}
		})
	}
}

// TestTargetEnterpriseHostVariants checks the host an install was given is read
// the same however it was written. GHES serves at the root of its host over TLS,
// so the scheme is dropped, a path has nothing to add, and the https the plugin
// calls is the plugin's own rather than whatever the value happened to say.
func TestTargetEnterpriseHostVariants(t *testing.T) {
	tests := []struct {
		host string
		web  string
	}{
		{"ghe.example.com", "https://ghe.example.com"},
		{"ghe.example.com/", "https://ghe.example.com"},
		{"https://ghe.example.com", "https://ghe.example.com"},
		{"https://ghe.example.com/", "https://ghe.example.com"},
		{"http://ghe.example.com/", "https://ghe.example.com"},
		{"HTTPS://GHE.example.com/", "https://GHE.example.com"},
		{"  ghe.example.com  ", "https://ghe.example.com"},
		{"ghe.example.com/ghes", "https://ghe.example.com"},
		{"ghe.example.com:8443", "https://ghe.example.com:8443"},
	}

	target := Target{Kind: "enterprise"}
	for _, tt := range tests {
		target.Host = tt.host
		if got := target.WebBase(); got != tt.web {
			t.Errorf("WebBase() with host %q = %q, want %q", tt.host, got, tt.web)
		}
		if got, want := target.APIBase(), tt.web+"/api/v3/"; got != want {
			t.Errorf("APIBase() with host %q = %q, want %q", tt.host, got, want)
		}
	}
}

// TestTargetEnterpriseWithoutHost checks the one enterprise install that cannot
// work — an enterprise kind with no host — says so with empty bases rather than
// a base that points at nothing. The chart refuses to render such an install; a
// plugin that gets one anyway makes no call and shows no link instead of
// calling https:// or linking a page that does not exist.
func TestTargetEnterpriseWithoutHost(t *testing.T) {
	for _, host := range []string{"", "   ", "/"} {
		target := Target{Kind: "enterprise", Host: host}
		if got := target.WebBase(); got != "" {
			t.Errorf("WebBase() with host %q = %q, want \"\"", host, got)
		}
		if got := target.APIBase(); got != "" {
			t.Errorf("APIBase() with host %q = %q, want \"\"", host, got)
		}
	}
}
