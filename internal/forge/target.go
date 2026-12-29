package forge

import "strings"

// The two GitHub an install of this plugin talks to. Each install names exactly
// one: the wizard asks for the kind and, for Enterprise Server, the host, and the
// chart's $GITHUB_TARGET_KIND/$GITHUB_HOST are the starting values it offers —
// because an App registered on github.com has no installations on a corporate
// server and vice versa, an install picks one target, never a list of them.
const (
	// TargetCloud is github.com.
	TargetCloud = "cloud"

	// TargetEnterprise is one GitHub Enterprise Server host, named by Host.
	TargetEnterprise = "enterprise"
)

// The cloud addresses, spelled once. The API base carries its trailing slash so
// a caller appends a path ("repos/owner/repo/issues") and cannot end up with a
// doubled or missing one; the web base does not, because a link joins on top of
// it and links are built from a host, not from a prefix.
const (
	cloudWebBase = "https://github.com"
	cloudAPIBase = "https://api.github.com/"
)

// Target is the GitHub this install of the plugin works on: the public github.com
// or one GitHub Enterprise Server host. It is the whole of the plugin's
// knowledge about where GitHub lives — every API base it calls and every web URL
// it shows is derived from these two fields, so an install pointed at an
// Enterprise Server never guesses and never hardcodes github.com.
//
// A target arrives from one of two places: stored on the install record (the
// wizard's answer, saved by apply), or read from the environment the chart sets
// ($GITHUB_TARGET_KIND and $GITHUB_HOST) as the default for installs that store
// none. Either way the values arrive as an admin wrote them: Host may carry a
// scheme and a trailing slash, and both are read as the same host.
type Target struct {
	// Kind is "cloud" or "enterprise". Anything else — including the empty
	// string an unset $GITHUB_TARGET_KIND leaves behind — reads as cloud, the
	// chart's own default.
	Kind string `json:"kind"`

	// Host is the Enterprise Server's host, with or without a scheme and with or
	// without a trailing slash: "ghe.example.com" and
	// "https://ghe.example.com/" are the same target. Unused for cloud, where
	// the host is github.com and is not configurable.
	Host string `json:"host,omitempty"`
}

// WebBase is the address the plugin links to: <base>/<owner>/<repo>/issues/<n>
// and <base>/<owner>/<repo>/pull/<n> are what a reader clicks. github.com for a
// cloud install, https://<host> for an Enterprise Server.
//
// It comes back empty only for an enterprise install with no host, which has no
// site to link to: callers render the repository and subject names as plain text
// rather than a link that leads nowhere.
func (t Target) WebBase() string {
	if t.Kind != TargetEnterprise {
		return cloudWebBase
	}
	host := NormalizeHost(t.Host)
	if host == "" {
		return ""
	}
	return "https://" + host
}

// APIBase is the prefix every GitHub API call is made against:
// https://api.github.com/ for a cloud install, https://<host>/api/v3/ for an
// Enterprise Server — the path GHES serves the same REST API under.
//
// It keeps its trailing slash, so appending a path gives a well-formed URL. Like
// WebBase it comes back empty for an enterprise install with no host, which has
// no API to call.
func (t Target) APIBase() string {
	if t.Kind != TargetEnterprise {
		return cloudAPIBase
	}
	host := NormalizeHost(t.Host)
	if host == "" {
		return ""
	}
	return "https://" + host + "/api/v3/"
}

// NormalizeHost reduces whatever an admin wrote — in $GITHUB_HOST or in the
// wizard's target step — to the host GitHub is reached at.
//
// The scheme is dropped rather than honored: a plugin that talks to GitHub talks
// https, and an http:// written into the value is a mistake this does not
// reproduce. What is left up to the first slash is the host — a GHES instance
// serves at the root of its host, so a path there is not part of the address, and
// a port (a GHES behind a non-standard one) is kept, since it is part of it.
func NormalizeHost(raw string) string {
	host := strings.TrimSpace(raw)

	// The scheme is matched case-insensitively; the host itself is left as
	// written, so the value that comes back is still recognisably the one that
	// was set.
	if lower := strings.ToLower(host); strings.HasPrefix(lower, "https://") {
		host = host[len("https://"):]
	} else if strings.HasPrefix(lower, "http://") {
		host = host[len("http://"):]
	}

	if slash := strings.IndexByte(host, '/'); slash >= 0 {
		host = host[:slash]
	}
	return strings.TrimSpace(host)
}
