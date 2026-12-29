// Package forge adapts GitHub's own shapes — webhook event payloads and web
// URLs — to the way AInsel talks about the work an agent did on GitHub.
//
// A run in AInsel is about one thing: an issue or a pull request. GitHub says the
// same thing in a webhook payload whose shape depends on which event fired, and
// points at it with a URL built from the install's target. This package is where
// both get read once, so the API, the MCP tools and the console agree on what a
// run's subject is and where it lives.
package forge

import (
	"encoding/json"
	"strings"
)

// Kind is what a subject is on GitHub: an issue or a pull request. It is not
// decoration — it decides which page a subject links to, and it is what tells a
// reader whether "number 12" is an issue or a pull request.
type Kind string

const (
	// KindIssue is a GitHub issue.
	KindIssue Kind = "issue"

	// KindPull is a GitHub pull request.
	KindPull Kind = "pull"
)

// Event types this adapter reads, named as GitHub names them in its
// X-GitHub-Event header. AInsel stores an event's type outside the body, so
// whoever fetched the event passes it in here.
const (
	eventIssues       = "issues"
	eventIssueComment = "issue_comment"

	// eventPullRequestFamily is the prefix of every event GitHub fires for a pull
	// request — pull_request, pull_request_review, pull_request_review_comment,
	// and any the platform adds later. They all carry the pull in the same place,
	// so they are all read the same way.
	eventPullRequestFamily = "pull_request"
)

// Subject is the issue or pull request a run worked on — the GitHub-side half of an
// AInsel run, and the only reason the plugin shows that issue or pull request at
// all.
type Subject struct {
	// Repo is the repository's full name, "owner/repo" — GitHub's
	// repository.full_name, and the segment every subject URL is built from.
	Repo string

	// Number is the issue or pull request number within Repo. It means different
	// things per Kind, which is why Kind travels with it.
	Number int

	// Kind says whether this subject is an issue or a pull request.
	Kind Kind

	// Title is the issue or pull request title — the thread's title for a comment,
	// since a comment is about the thread it sits under.
	Title string

	// Branch is the source branch of a pull request, where the payload carries one.
	// It is empty for an issue, and — because GitHub does not send it there — for a
	// comment on a pull request too.
	Branch string

	// Body is the text the event carried: the issue or pull request body, or, for a
	// comment event, the comment itself — what the run was asked to act on.
	Body string
}

// webhookPayload is a GitHub webhook body, read only as far as a subject needs.
// Everything else a payload carries — labels, assignees, reviewers, the commit list,
// the sender, the App installation — is left unread, so a payload with fields this
// build has never seen still parses.
type webhookPayload struct {
	Repository webhookRepository `json:"repository"`
	Issue      *webhookIssue     `json:"issue"`
	Comment    *webhookComment   `json:"comment"`

	// PullRequest is the pull itself, on a pull_request event and on every event in
	// that family. An issue_comment does not carry it, not even when its issue is a
	// pull request — GitHub marks that inside the issue instead — which is why the
	// two comment cases are told apart by issue.PullRequest and not by this field.
	PullRequest *webhookPullRequest `json:"pull_request"`
}

// webhookRepository is the repository half of a payload: its full name. An
// installation event names its repositories in a list instead and has no repository
// of its own, so it has no subject.
type webhookRepository struct {
	FullName string `json:"full_name"`
}

// webhookIssue is the issue half of an issues or issue_comment payload. For a
// comment on a pull request this is the pull's mirror issue — a pull is an issue to
// GitHub — and its number is the pull's number.
type webhookIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`

	// PullRequest is the marker GitHub puts on an issue that is really a pull
	// request. Its presence is the whole of the answer: an issue_comment on a pull
	// request has nothing else to say so.
	PullRequest *webhookIssuePullRequest `json:"pull_request"`
}

// webhookIssuePullRequest is the marker pointing at the pull behind an issue. It
// carries links and no number — the issue's own number is the pull's — and no
// branch, which is why a comment on a pull request has an empty Branch.
type webhookIssuePullRequest struct {
	URL     string `json:"url"`
	HTMLURL string `json:"html_url"`
}

// webhookComment is the comment an issue_comment event carries.
type webhookComment struct {
	Body string `json:"body"`
}

// webhookPullRequest is the pull request half of a pull_request event and of every
// event in that family.
type webhookPullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Head   struct {
		Ref string `json:"ref"`
	} `json:"head"`
}

// SubjectFromEvent reads the issue or pull request an event is about out of the
// payload GitHub sent for it. The event type decides the reading, because the same
// body shape means different things per event: a comment is about its thread, a pull
// request event is about the pull.
//
// It reports false when the event is about nothing an AInsel run works on — an
// installation event, any event type this build does not know, or a body that names
// no repository. Callers skip those runs rather than show them as subject-less work.
func SubjectFromEvent(eventType string, payload []byte) (Subject, bool) {
	var p webhookPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return Subject{}, false
	}

	repo := strings.TrimSpace(p.Repository.FullName)
	if repo == "" {
		return Subject{}, false
	}

	switch {
	case eventType == eventIssues || eventType == eventIssueComment:
		if p.Issue == nil {
			return Subject{}, false
		}
		s := Subject{
			Repo:   repo,
			Number: p.Issue.Number,
			Kind:   KindIssue,
			Title:  p.Issue.Title,
			Body:   p.Issue.Body,
		}
		if eventType == eventIssueComment {
			// What the run was handed is the comment, not the text of the thread it
			// was written under.
			if p.Comment != nil {
				s.Body = p.Comment.Body
			}
			// A pull request is an issue to GitHub, so a comment on one arrives as an
			// issue_comment with the pull marked inside its issue. That pull is what
			// the run worked on, so it sets the kind. There is no branch to read:
			// GitHub sends the marker and nothing else about the pull here.
			if p.Issue.PullRequest != nil {
				s.Kind = KindPull
			}
		}
		return s, true

	case strings.HasPrefix(eventType, eventPullRequestFamily):
		// pull_request and its siblings (pull_request_review,
		// pull_request_review_comment, and any GitHub adds later) all carry the pull
		// in the same place.
		pr := p.PullRequest
		if pr == nil {
			return Subject{}, false
		}
		return Subject{
			Repo:   repo,
			Number: pr.Number,
			Kind:   KindPull,
			Title:  pr.Title,
			Branch: pr.Head.Ref,
			Body:   pr.Body,
		}, true
	}

	// installation_*, and anything unknown: no issue, no pull request.
	return Subject{}, false
}
