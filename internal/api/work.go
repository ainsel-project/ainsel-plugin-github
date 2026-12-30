package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/hub"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

// -- the routes' answers ---------------------------------------------------------------

// The bodies these routes answer with. They are the console's contract: what it maps over
// is written here, and nothing that was only ever needed to build the answer travels with
// it.

type nowResponse struct {
	Runs []runView `json:"runs"`

	// Reason is the additive reason of an empty answer: empty unless the empty list
	// is an empty observation, where it names what is missing.
	Reason string `json:"reason,omitempty"`
}

type workResponse struct {
	Repos []repoView `json:"repos"`

	// Reason is the additive reason of an empty answer, as on the now page.
	Reason string `json:"reason,omitempty"`
}

type itemResponse struct {
	Item itemView `json:"item"`
}

type invocationResponse struct {
	Item itemView `json:"item"`

	// SiblingsCostUSD is what the item's other runs have cost — null when any of them
	// was never priced.
	SiblingsCostUSD   *float64 `json:"siblingsCostUsd"`
	SiblingsCostKnown bool     `json:"siblingsCostKnown"`
}

// subjectView is the issue or pull request a thread is, in the words the console shows it
// in.
type subjectView struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Kind   string `json:"kind"`
	Title  string `json:"title,omitempty"`
	Branch string `json:"branch,omitempty"`

	// Body is the text the run was handed: the issue or pull body, or the comment a
	// run was answering. It is the longest thing on this page, and it is what a reader
	// recognises the thread by.
	Body string `json:"body,omitempty"`
}

// runView is one AInsel run as the work list shows it.
type runView struct {
	ID        string     `json:"id"`
	Agent     string     `json:"agent"`
	AgentName string     `json:"agentName,omitempty"`
	Role      string     `json:"role"`
	Status    string     `json:"status"`
	Connector string     `json:"connector"`
	Start     time.Time  `json:"start"`
	End       *time.Time `json:"end,omitempty"`

	// DurationMs is the run's finished time in whole milliseconds. A duration that goes
	// out in nanoseconds is a number no reader can show as a duration. A run that has
	// not finished has no finished duration, and no field of one: zero would read as a
	// run that ended the moment it started.
	DurationMs *int64 `json:"durationMs,omitempty"`

	// CostUSD is null whenever CostKnown is false. A cost nobody measured is not zero,
	// and a work page that says $0.00 for a run it never priced tells the admin their
	// agents were free.
	CostUSD   *float64 `json:"costUsd"`
	CostKnown bool     `json:"costKnown"`

	Subject subjectView `json:"subject"`

	// URL is the thread's page on GitHub. For a run inside an item it is that item's
	// page, because every run of an item is about that same thread.
	URL string `json:"url"`

	// IssueURL is the issue a run's pull request closes, when the pull says which. The
	// routes that show runs inside items leave it out: those already show the nesting
	// the item's own shape carries.
	IssueURL string `json:"issueUrl,omitempty"`
}

// itemView is one issue or pull request the agents worked on.
type itemView struct {
	Subject subjectView `json:"subject"`
	URL     string      `json:"url"`
	Runs    []runView   `json:"runs"`

	// DurationMs is the item's finished runs' time, added together, in milliseconds. An
	// item still running has the finished part of its work in here and nothing more.
	DurationMs int64 `json:"durationMs"`

	CostUSD      *float64  `json:"costUsd"`
	CostKnown    bool      `json:"costKnown"`
	LastActivity time.Time `json:"lastActivity"`

	// PRs are the pulls filed under this issue, empty on a pull. Never null: the
	// console maps over it, and an empty list is a shorter answer than a missing one.
	PRs []itemView `json:"prs"`
}

// repoView is one repository's work, with its runs' cost counted once each — including the
// runs of the pulls nested under an issue.
type repoView struct {
	Repo      string     `json:"repo"`
	URL       string     `json:"url"`
	Items     []itemView `json:"items"`
	CostUSD   *float64   `json:"costUsd"`
	CostKnown bool       `json:"costKnown"`
}

func reposToViews(groups []work.RepoGroup) []repoView {
	views := make([]repoView, 0, len(groups))
	for _, g := range groups {
		views = append(views, repoView{
			Repo:      g.Repo,
			URL:       g.URL,
			Items:     itemsToViews(g.Items),
			CostUSD:   money(g.CostUSD, g.CostKnown),
			CostKnown: g.CostKnown,
		})
	}
	return views
}

func itemsToViews(items []work.Item) []itemView {
	views := make([]itemView, 0, len(items))
	for _, it := range items {
		views = append(views, itemToView(it))
	}
	return views
}

func itemToView(it work.Item) itemView {
	return itemView{
		Subject:      subjectToView(it.Subject),
		URL:          it.URL,
		Runs:         runsToViews(it.Runs, it.URL),
		DurationMs:   it.Duration.Milliseconds(),
		CostUSD:      money(it.CostUSD, it.CostKnown),
		CostKnown:    it.CostKnown,
		LastActivity: it.LastActivity,
		PRs:          itemsToViews(it.PRs),
	}
}

// runsToViews is an item's runs, each on the item's page.
func runsToViews(runs []work.Run, url string) []runView {
	views := make([]runView, 0, len(runs))
	for _, r := range runs {
		views = append(views, runToView(r, url))
	}
	return views
}

func runToView(r work.Run, url string) runView {
	return runView{
		ID:         r.ID,
		Agent:      r.Agent,
		AgentName:  r.AgentName,
		Role:       r.Role,
		Status:     r.Status,
		Connector:  r.Connector,
		Start:      r.Start,
		End:        r.End,
		DurationMs: finishedMs(r),
		CostUSD:    money(r.CostUSD, r.CostKnown),
		CostKnown:  r.CostKnown,
		Subject:    subjectToView(r.Subject),
		URL:        url,
	}
}

func nowRunToView(n NowRun) runView {
	view := runToView(n.Run, n.URL)
	view.IssueURL = n.IssueURL
	return view
}

func subjectToView(s forge.Subject) subjectView {
	return subjectView{
		Repo:   s.Repo,
		Number: s.Number,
		Kind:   string(s.Kind),
		Title:  s.Title,
		Branch: s.Branch,
		Body:   s.Body,
	}
}

// money is a cost as these bodies carry it: a number when it was measured, and null when
// it was not. A pointer rather than an omitempty field, so the null arrives in the answer
// rather than the field going missing and leaving the console to guess which of the two it
// was.
func money(usd float64, known bool) *float64 {
	if !known {
		return nil
	}
	return &usd
}

// finishedMs is a run's finished time in milliseconds, or nil for a run that has not
// finished. An end that lands before its start is bad data and reports no duration rather
// than a negative one, which is what work.Build leaves out of a total for the same reason.
func finishedMs(r work.Run) *int64 {
	if r.End == nil {
		return nil
	}
	d := r.End.Sub(r.Start)
	if d < 0 {
		return nil
	}
	ms := d.Milliseconds()
	return &ms
}

// -- the answers every route gives the same way ----------------------------------------

// serve runs one read as the caller the request arrived with, and answers with what it
// returns.
func serve(w http.ResponseWriter, r *http.Request, read func(context.Context) (any, error)) {
	ctx, ok := callerContext(w, r)
	if !ok {
		return
	}
	out, err := read(ctx)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// callerContext puts the credential the hub forwarded on the request's context, so every
// hub call the read makes is made as the caller who asked, and the hub answers with
// exactly what they may see (ruling C5).
//
// A request that arrived with no credential is refused rather than answered from the
// plugin's own identity: a background read sees every group the chart grants the plugin,
// and work that nobody behind this request asked for has no business arriving in a
// console. It is also the answer a plugin started on its own gives — no hub, so no
// forwarded credential, so nothing to read as.
func callerContext(w http.ResponseWriter, r *http.Request) (context.Context, bool) {
	credential := hub.CredentialFromRequest(r)
	if credential == "" {
		writeError(w, http.StatusUnauthorized, "missing credential")
		return nil, false
	}
	return hub.WithCredential(r.Context(), credential), true
}

// answerError is a request's answer that is a status rather than a body: what went wrong,
// and the one line to say it with. A read returns one instead of writing it, so the gate
// above and the mapping from error to reply stay in one place.
type answerError struct {
	status  int
	message string
}

func (e *answerError) Error() string { return "api: " + e.message }

func badRequest(message string) error {
	return &answerError{status: http.StatusBadRequest, message: message}
}

func notFound(message string) error {
	return &answerError{status: http.StatusNotFound, message: message}
}

// adminGate is the write routes' door: a credential, and an admin user behind it.
// A request that has neither is refused before the handler runs, so nothing a
// write would store happens for a caller the plugin may not let write.
func adminGate(w http.ResponseWriter, r *http.Request, handler func(context.Context, *hub.Caller) error) {
	credential := hub.CredentialFromRequest(r)
	if credential == "" {
		writeError(w, http.StatusUnauthorized, "missing credential")
		return
	}

	caller, ok := hub.CallerFromRequest(r)
	if !ok || caller.Kind != "user" || !caller.IsAdmin {
		writeError(w, http.StatusForbidden, "admin only")
		return
	}

	ctx := hub.WithCredential(r.Context(), credential)
	if err := handler(ctx, &caller); err != nil {
		writeFailure(w, err)
	}
}

// hubFailureText is the sentence a hub failure answers with: the hub's own words when it
// left any on the failure body (StatusError.Message, capped by the transport at 4 KiB),
// and the fixed text otherwise.
func hubFailureText(status *hub.StatusError, fallback string) string {
	if status != nil && status.Message != "" {
		return status.Message
	}
	return fallback
}

// writeFailure turns what a read came back with into an answer. The three hub answers are
// the ones the console has to tell apart: nothing was configured, the caller may not see
// this, the hub did not answer.
func writeFailure(w http.ResponseWriter, err error) {
	var answer *answerError
	if errors.As(err, &answer) {
		writeError(w, answer.status, answer.message)
		return
	}

	switch {
	case errors.Is(err, ErrHubNotConfigured):
		// A steady state of a plugin run on its own, so it is answered rather than
		// logged: a plugin that logs on every poll is a plugin nobody reads.
		writeError(w, http.StatusServiceUnavailable, "hub not configured")
	case errors.Is(err, errStore):
		// The plugin's own database: neither the hub's answer nor the caller's
		// fault. The text names the query and the directory, never a credential.
		log.Printf("api: %v", err)
		writeError(w, http.StatusInternalServerError, "install store unavailable")
	case errors.Is(err, errGroups):
		// The plugin's own store of observed groups: the same rule as errStore.
		log.Printf("api: %v", err)
		writeError(w, http.StatusInternalServerError, "observed groups unavailable")
	default:
		// Anything else came from the hub. A 403 is the hub working and saying this
		// caller may not see it, which is the caller's answer, not a failure to hide;
		// everything else is a hub the plugin got no reply out of.
		var status *hub.StatusError
		if errors.As(err, &status) && status.Code == http.StatusForbidden {
			log.Printf("api: hub refused the caller (%d)", status.Code)
			writeError(w, http.StatusForbidden, hubFailureText(status, "forbidden"))
			return
		}
		if errors.As(err, &status) {
			// The status is the whole of the mapping and the message is the hub's own
			// words about it: a request's text never carries the credential — the
			// message is the answer's body, capped by the transport, and the credential
			// travels only in a request header.
			log.Printf("api: hub returned %d: %q", status.Code, status.Message)
			writeError(w, http.StatusBadGateway, hubFailureText(status, "hub unavailable"))
		} else {
			log.Printf("api: hub did not answer")
			writeError(w, http.StatusBadGateway, "hub unavailable")
		}
	}
}

// writeJSON answers with a body.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status line is already out, so an encode failure leaves the client with a
	// short body; the usual cause is the client having gone.
	_ = json.NewEncoder(w).Encode(body)
}

// writeError answers with the one field a failure has.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{Error: message})
}

// parseSince reads the `since` parameter: a window in days ("7d"), a moment in RFC3339, or
// nothing at all, which is the service's own default.
//
// A value that is neither is refused rather than read as the default: a console that asks
// for a week and is handed a month has been told something it did not ask.
func parseSince(r *http.Request) (time.Time, error) {
	raw := r.URL.Query().Get("since")
	if raw == "" {
		return time.Time{}, nil
	}
	if d, ok := daysBack(raw); ok {
		return time.Now().Add(-d), nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, badRequest("invalid since")
	}
	return at, nil
}

// daysBack reads the "<N>d" form: a whole number of days back from now. A negative count is
// not a window into the future, and a non-integer is not a window at all.
func daysBack(raw string) (time.Duration, bool) {
	digits, found := strings.CutSuffix(raw, "d")
	if !found {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 0 {
		return 0, false
	}
	return time.Duration(n) * 24 * time.Hour, true
}
