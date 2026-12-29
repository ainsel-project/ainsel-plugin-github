package forge

import "testing"

// TestRepoURL checks the two ways an install's web base is written — the cloud host
// and an Enterprise Server host with or without a trailing slash — all produce the
// same repository URL, and that a repository whose name carries dots and a dash is
// joined untouched rather than escaped. Every issue, pull request and repo the
// plugin shows carries one of these URLs, so a doubled or dropped slash would be a
// broken link the admin has to notice, not a test.
func TestRepoURL(t *testing.T) {
	tests := []struct {
		base string
		repo string
		want string
	}{
		{"https://github.com", "ainsel-project/ainsel", "https://github.com/ainsel-project/ainsel"},
		{"https://github.com/", "ainsel-project/ainsel", "https://github.com/ainsel-project/ainsel"},
		{"https://ghe.example.com", "octocat/hello-world", "https://ghe.example.com/octocat/hello-world"},
		{"https://ghe.example.com/", "octocat/hello-world", "https://ghe.example.com/octocat/hello-world"},
		{"https://ghe.example.com", "a.b/c-d", "https://ghe.example.com/a.b/c-d"},
		{"https://ghe.example.com/", "a.b/c-d", "https://ghe.example.com/a.b/c-d"},
	}

	for _, tt := range tests {
		if got := RepoURL(tt.base, tt.repo); got != tt.want {
			t.Errorf("RepoURL(%q, %q) = %q, want %q", tt.base, tt.repo, got, tt.want)
		}
	}
}

// TestIssueURL pins the issue link shape: <base>/<owner>/<repo>/issues/<n>.
func TestIssueURL(t *testing.T) {
	tests := []struct {
		base string
		repo string
		n    int
		want string
	}{
		{"https://github.com", "octocat/hello-world", 7, "https://github.com/octocat/hello-world/issues/7"},
		{"https://github.com/", "octocat/hello-world", 7, "https://github.com/octocat/hello-world/issues/7"},
		{"https://ghe.example.com", "octocat/hello-world", 7, "https://ghe.example.com/octocat/hello-world/issues/7"},
		{"https://ghe.example.com/", "octocat/hello-world", 7, "https://ghe.example.com/octocat/hello-world/issues/7"},
		{"https://github.com", "a.b/c-d", 142, "https://github.com/a.b/c-d/issues/142"},
		{"https://ghe.example.com/", "a.b/c-d", 142, "https://ghe.example.com/a.b/c-d/issues/142"},
		// A number that is not a number has no page to point at.
		{"https://github.com", "octocat/hello-world", 0, ""},
		{"https://github.com", "octocat/hello-world", -3, ""},
	}

	for _, tt := range tests {
		if got := IssueURL(tt.base, tt.repo, tt.n); got != tt.want {
			t.Errorf("IssueURL(%q, %q, %d) = %q, want %q", tt.base, tt.repo, tt.n, got, tt.want)
		}
	}
}

// TestPullURL pins the pull request link shape: <base>/<owner>/<repo>/pull/<n> —
// "pull", the path GitHub serves. "pulls" is Forgejo's and GitHub only redirects
// from it, so a link that says "pulls" is a round trip a link should not make.
func TestPullURL(t *testing.T) {
	tests := []struct {
		base string
		repo string
		n    int
		want string
	}{
		{"https://github.com", "ainsel-project/ainsel", 12, "https://github.com/ainsel-project/ainsel/pull/12"},
		{"https://github.com/", "ainsel-project/ainsel", 12, "https://github.com/ainsel-project/ainsel/pull/12"},
		{"https://ghe.example.com", "ainsel-project/ainsel", 12, "https://ghe.example.com/ainsel-project/ainsel/pull/12"},
		{"https://ghe.example.com/", "ainsel-project/ainsel", 12, "https://ghe.example.com/ainsel-project/ainsel/pull/12"},
		{"https://github.com", "a.b/c-d", 88, "https://github.com/a.b/c-d/pull/88"},
		{"https://ghe.example.com/", "a.b/c-d", 88, "https://ghe.example.com/a.b/c-d/pull/88"},
		{"https://github.com", "ainsel-project/ainsel", 0, ""},
		{"https://github.com", "ainsel-project/ainsel", -3, ""},
	}

	for _, tt := range tests {
		if got := PullURL(tt.base, tt.repo, tt.n); got != tt.want {
			t.Errorf("PullURL(%q, %q, %d) = %q, want %q", tt.base, tt.repo, tt.n, got, tt.want)
		}
	}
}

// TestSubjectURL checks a subject's link comes from its kind: the same number reads
// as an issue on one subject and a pull request on the other, and a subject that
// cannot be linked at all — no number, no repository, no kind — gives the empty
// string rather than a URL that leads nowhere.
func TestSubjectURL(t *testing.T) {
	const base = "https://ghe.example.com/"

	tests := []struct {
		name    string
		subject Subject
		want    string
	}{
		{
			name:    "issue",
			subject: Subject{Repo: "ainsel-project/ainsel", Number: 7, Kind: KindIssue},
			want:    "https://ghe.example.com/ainsel-project/ainsel/issues/7",
		},
		{
			name:    "pull",
			subject: Subject{Repo: "ainsel-project/ainsel", Number: 12, Kind: KindPull},
			want:    "https://ghe.example.com/ainsel-project/ainsel/pull/12",
		},
		{
			name:    "same number, other kind, other page",
			subject: Subject{Repo: "a.b/c-d", Number: 12, Kind: KindIssue},
			want:    "https://ghe.example.com/a.b/c-d/issues/12",
		},
		{
			name:    "no number",
			subject: Subject{Repo: "ainsel-project/ainsel", Number: 0, Kind: KindIssue},
			want:    "",
		},
		{
			name:    "no number on a pull either",
			subject: Subject{Repo: "ainsel-project/ainsel", Number: 0, Kind: KindPull},
			want:    "",
		},
		{
			name:    "no repository",
			subject: Subject{Repo: "", Number: 7, Kind: KindIssue},
			want:    "",
		},
		{
			name:    "no kind",
			subject: Subject{Repo: "ainsel-project/ainsel", Number: 7, Kind: ""},
			want:    "",
		},
		{
			name:    "empty subject",
			subject: Subject{},
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SubjectURL(base, tt.subject); got != tt.want {
				t.Errorf("SubjectURL(%+v) = %q, want %q", tt.subject, got, tt.want)
			}
		})
	}
}

// TestSubjectURLNoTarget checks a plugin that was never given a web base — an
// enterprise install with no host, which is the only way Target.WebBase comes back
// empty — links nothing: the answer is the empty string, which the console and the
// MCP tools render as plain text, never a root-relative path that looks like a link.
func TestSubjectURLNoTarget(t *testing.T) {
	s := Subject{Repo: "ainsel-project/ainsel", Number: 7, Kind: KindIssue}
	if got := SubjectURL("", s); got != "" {
		t.Errorf(`SubjectURL("", issue) = %q, want ""`, got)
	}
	if got := RepoURL("", "ainsel-project/ainsel"); got != "" {
		t.Errorf(`RepoURL("", "ainsel-project/ainsel") = %q, want ""`, got)
	}
}

// TestSubjectURLFromTarget ties the two halves together: a link built from a
// target's own web base is the page that target's GitHub serves — the cloud one for
// a cloud install, the host's for an Enterprise Server written with a trailing
// slash. This is the pair every row of the console and every MCP result shows.
func TestSubjectURLFromTarget(t *testing.T) {
	subject := Subject{Repo: "ainsel-project/ainsel", Number: 12, Kind: KindPull}

	tests := []struct {
		target Target
		want   string
	}{
		{Target{Kind: "cloud"}, "https://github.com/ainsel-project/ainsel/pull/12"},
		{Target{Kind: "enterprise", Host: "ghe.example.com"}, "https://ghe.example.com/ainsel-project/ainsel/pull/12"},
		{Target{Kind: "enterprise", Host: "https://ghe.example.com/"}, "https://ghe.example.com/ainsel-project/ainsel/pull/12"},
		{Target{Kind: "enterprise"}, ""},
	}

	for _, tt := range tests {
		if got := SubjectURL(tt.target.WebBase(), subject); got != tt.want {
			t.Errorf("SubjectURL(%+v.WebBase()) = %q, want %q", tt.target, got, tt.want)
		}
	}
}
