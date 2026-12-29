package forge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture reads one trimmed GitHub webhook payload from testdata. The payloads are
// the fixtures a subject is extracted from, so a test that misnames a file has to
// fail loudly rather than parse an empty body.
func fixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

// TestSubjectFromEvent walks the webhook payloads a GitHub App's webhook delivers
// and checks which of them name an issue or pull request a run worked on, and what
// that subject is. An installation event names repositories, never one issue or
// pull, and neither does an event type GitHub does not send for one, so those are
// the cases that must come back as "no subject" rather than as a half-empty one.
func TestSubjectFromEvent(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		fixture   string
		repo      string
		number    int
		kind      Kind
		title     string
		wantOK    bool
	}{
		{
			name:      "issues",
			eventType: "issues",
			fixture:   "issues.json",
			repo:      "octocat/hello-world",
			number:    7,
			kind:      KindIssue,
			title:     "Nightly sync job silently skips deleted repos",
			wantOK:    true,
		},
		{
			name:      "comment on an issue stays an issue",
			eventType: "issue_comment",
			fixture:   "issue_comment_issue.json",
			repo:      "octocat/hello-world",
			number:    7,
			kind:      KindIssue,
			title:     "Nightly sync job silently skips deleted repos",
			wantOK:    true,
		},
		{
			// The one GitHub does it differently: a comment on a pull request
			// arrives as an issue_comment whose issue carries a pull_request
			// marker and with no pull_request of its own. That pull is what the
			// run worked on, so it is what the subject has to be.
			name:      "comment on a pull request is a pull",
			eventType: "issue_comment",
			fixture:   "issue_comment_pull.json",
			repo:      "ainsel-project/ainsel",
			number:    12,
			kind:      KindPull,
			title:     "Add offline deck cache",
			wantOK:    true,
		},
		{
			name:      "pull_request",
			eventType: "pull_request",
			fixture:   "pull_request.json",
			repo:      "ainsel-project/ainsel",
			number:    88,
			kind:      KindPull,
			title:     "Register the github plugin in the chart",
			wantOK:    true,
		},
		{
			// A review is its own event type, but GitHub sends the pull alongside
			// it in the same place a pull_request event does.
			name:      "pull_request_review",
			eventType: "pull_request_review",
			fixture:   "pull_request_review.json",
			repo:      "ainsel-project/ainsel",
			number:    12,
			kind:      KindPull,
			title:     "Add offline deck cache",
			wantOK:    true,
		},
		{
			name:      "installation_repositories has no subject",
			eventType: "installation_repositories",
			fixture:   "installation_repositories.json",
			wantOK:    false,
		},
		{
			// The event type decides, not the payload: a body that does name a
			// pull request is still not one when the event says otherwise.
			name:      "an installation event naming a pull still has no subject",
			eventType: "installation_repositories",
			fixture:   "pull_request.json",
			wantOK:    false,
		},
		{
			name:      "unknown event type has no subject",
			eventType: "some_future_event",
			fixture:   "issues.json",
			wantOK:    false,
		},
		{
			name:      "missing event type has no subject",
			eventType: "",
			fixture:   "issues.json",
			wantOK:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := SubjectFromEvent(tt.eventType, fixture(t, tt.fixture))
			if ok != tt.wantOK {
				t.Fatalf("SubjectFromEvent(%q) ok = %v, want %v (subject %+v)", tt.eventType, ok, tt.wantOK, s)
			}
			if !ok {
				return
			}
			if s.Repo != tt.repo {
				t.Errorf("Repo = %q, want %q", s.Repo, tt.repo)
			}
			if s.Number != tt.number {
				t.Errorf("Number = %d, want %d", s.Number, tt.number)
			}
			if s.Kind != tt.kind {
				t.Errorf("Kind = %q, want %q", s.Kind, tt.kind)
			}
			if s.Title != tt.title {
				t.Errorf("Title = %q, want %q", s.Title, tt.title)
			}
		})
	}
}

// TestSubjectFromEventBranchAndBody checks the two fields that say what the run was
// actually handed: the branch a pull request works on, and the text the event
// carried. For a pull request that is the pull's own body; for a comment it is the
// comment, not the body of the issue or pull the comment sits under.
func TestSubjectFromEventBranchAndBody(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		fixture   string
		branch    string
		body      string
	}{
		{
			name:      "issue body",
			eventType: "issues",
			fixture:   "issues.json",
			branch:    "",
			body:      "The registry lists nine repositories; the sync log only mentions seven.",
		},
		{
			name:      "comment on an issue carries the comment",
			eventType: "issue_comment",
			fixture:   "issue_comment_issue.json",
			branch:    "",
			body:      "Reproduced on a fresh install: the two deleted remotes are the ones missing.",
		},
		{
			// GitHub puts the branch nowhere in an issue_comment payload — the
			// issue.pull_request marker only points at the pull — so a comment on
			// a pull has a kind and no branch. A caller that needs the branch
			// asks GitHub for the pull; this does not invent one.
			name:      "comment on a pull carries the comment, and no branch",
			eventType: "issue_comment",
			fixture:   "issue_comment_pull.json",
			branch:    "",
			body:      "Please cover the eviction path before this merges.",
		},
		{
			name:      "pull request carries its own body and head branch",
			eventType: "pull_request",
			fixture:   "pull_request.json",
			branch:    "feat/register-github-plugin",
			body:      "Adds the Plugin resource for the github plugin, off by default.",
		},
		{
			name:      "review of a pull carries the pull's body and head branch",
			eventType: "pull_request_review",
			fixture:   "pull_request_review.json",
			branch:    "feat/offline-cache",
			body:      "Caches the active deck in IndexedDB and falls back to the network on a miss.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := SubjectFromEvent(tt.eventType, fixture(t, tt.fixture))
			if !ok {
				t.Fatalf("SubjectFromEvent(%q) reported no subject", tt.eventType)
			}
			if s.Branch != tt.branch {
				t.Errorf("Branch = %q, want %q", s.Branch, tt.branch)
			}
			// A real body carries several paragraphs; the fixtures keep the
			// first line as the part worth pinning.
			if !strings.HasPrefix(s.Body, tt.body) {
				t.Errorf("Body = %q, want it to start with %q", s.Body, tt.body)
			}
		})
	}
}

// TestIssueCommentOnPullFixtureIsGitsShape checks the fixture that a comment on a
// pull request is classified by really is GitHub's payload and not Forgejo's: the
// pull is marked inside the issue, and there is no top-level pull_request to read.
// Were the fixture wrong, the pull-comment case would pass for the wrong reason.
func TestIssueCommentOnPullFixtureMatchesGitHub(t *testing.T) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(fixture(t, "issue_comment_pull.json"), &payload); err != nil {
		t.Fatalf("fixture is not JSON: %v", err)
	}
	if _, ok := payload["pull_request"]; ok {
		t.Fatal(`fixture carries a top-level "pull_request"; GitHub sends the marker inside "issue"`)
	}

	var issue struct {
		PullRequest *json.RawMessage `json:"pull_request"`
	}
	if err := json.Unmarshal(payload["issue"], &issue); err != nil {
		t.Fatalf(`fixture's "issue" is not an object: %v`, err)
	}
	if issue.PullRequest == nil {
		t.Fatal(`fixture's issue has no "pull_request" marker, so it is not a pull request`)
	}
}

// TestSubjectFromEventMalformedPayload checks that a body which is not JSON at all,
// or is JSON that names no repository, is reported as "no subject" instead of a
// panic or an empty subject a later link builder would have to guess at.
func TestSubjectFromEventMalformedPayload(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		payload   string
	}{
		{"not json", "issues", `not json at all`},
		{"empty body", "issues", ``},
		{"no repository", "issues", `{"issue":{"number":7,"title":"t"}}`},
		{
			// An installation event lists repositories in repositories_added;
			// there is no single repository to name a subject by.
			name:      "repositories named in a list are not a repository",
			eventType: "issues",
			payload:   `{"repositories":[{"full_name":"ainsel-project/ainsel"}],"issue":{"number":7}}`,
		},
		{"issue event without an issue", "issues", `{"repository":{"full_name":"ainsel-project/ainsel"}}`},
		{"comment event without an issue", "issue_comment", `{"repository":{"full_name":"ainsel-project/ainsel"}}`},
		{"pull request event without a pull", "pull_request", `{"repository":{"full_name":"ainsel-project/ainsel"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if s, ok := SubjectFromEvent(tt.eventType, []byte(tt.payload)); ok {
				t.Errorf("SubjectFromEvent(%q, %s) = %+v, want no subject", tt.eventType, tt.payload, s)
			}
		})
	}
}
