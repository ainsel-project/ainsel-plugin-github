package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

var _ Client = (*HTTPClient)(nil)

// pluginID is this plugin's id: the one the manifest declares and the hub registered the
// Plugin CR under. It is spelled here rather than read from the manifest, because the
// call that needs it is the very first one a plugin makes and has to work before
// anything has parsed a manifest.
const pluginID = "github"

// credentialsPath is where a plugin mints its own background credential: a POST with no
// body and no auth, which the hub answers only when the request comes from one of the
// plugin's verified pod IPs (status.verifiedEndpoints). It is not an /api/v1 route, so
// the route gate — and with it every permission — is out of the way; the address is the
// authentication.
const credentialsPath = "/api/internal/plugins/" + pluginID + "/credentials"

// listPageSize is AInsel's maximum page size. Reading a collection at its default of 50
// would be a round trip per fifty resources for a hub that lets the whole page be asked
// for at once.
const listPageSize = 200

// backgroundRenewBefore is how early a cached background credential is replaced. A call
// that starts a moment before the token expires would be refused for being a moment
// late, so the mint happens while there is still margin on the credential in hand.
const backgroundRenewBefore = 30 * time.Second

// costRange is the window the token metrics are read over. AInsel accepts at most 7d on
// that endpoint (template issue #11), so a run whose event is older than a week has no
// cost to read and is reported as unknown — never as free.
const costRange = "7d"

// maxConcurrentEventReads is how many event payloads Runs keeps in flight at once. One
// page is up to 200 runs and nearly as many distinct events, and a hub on the same
// cluster is not obliged to answer two hundred reads at once; eight at a time reads a
// page of slow events in a few round trips rather than a page of them in turn.
const maxConcurrentEventReads = 8

// HTTPClient is the Client that calls a real hub over HTTP, on the transport
// NewTransport built. It is the caller's hands: every method sends the credential staged
// on the context, and the plugin's own background credential only on a context
// deliberately marked WithBackground — work with no user behind it. A call made on a
// context with neither is refused, so one that forgot its caller never acts as the
// plugin.
//
// The wizard's writes are the background identity's job even though they run inside the
// admin's request: the hub derives a create's managedBy stamp from the authenticated
// caller, so a create that wants to name this plugin has to arrive as the plugin, and a
// stamped resource answers every other caller with 409. The wizard's reads stay the
// caller's, so what a screen shows is what that caller may see. GitHub's webhooks are
// posted to the hub's connector, not to the plugin, so no webhook work arrives here.
type HTTPClient struct {
	transport *Transport

	// now is the clock the credential cache reads. A field so a test can move time
	// instead of waiting for it.
	now func() time.Time

	// mu guards the cached background credential, which any goroutine in the plugin
	// may need at any time. It is held across the mint so two goroutines that start
	// out with no token do not both go minting one.
	mu          sync.Mutex
	bgToken     string
	bgExpiresAt time.Time
}

// NewHTTPClient builds the hub client for a hub reached over t. No transport means no
// hub — NewTransport hands one back only for a non-empty HUB_URL — and then no client
// comes back either, which is how every caller here learns to skip the call rather than
// fail it.
func NewHTTPClient(t *Transport) *HTTPClient {
	if t == nil {
		return nil
	}
	return &HTTPClient{transport: t, now: time.Now}
}

// get reads one path as the caller of ctx, and post writes one. Both are the transport's
// verbs with the credential resolved, which is the only thing a call made through this
// client adds to a call made through the transport.
func (c *HTTPClient) get(ctx context.Context, path string, query url.Values, out any) error {
	cred, err := c.credential(ctx)
	if err != nil {
		return err
	}
	return c.transport.GetJSON(ctx, cred, path, query, out)
}

// credential is the credential to call the hub with: the caller's own when their request
// is behind this call, so the hub answers with exactly what they may see; the plugin's
// own only on a context marked WithBackground, which is how an entry point says this work
// has no user behind it. A context with neither is a call that should not be made: it
// fails here, without asking the hub anything, rather than silently acting as the plugin
// where the caller may not have been able to.
func (c *HTTPClient) credential(ctx context.Context) (string, error) {
	if cred := credentialFromContext(ctx); cred != "" {
		return cred, nil
	}
	if backgroundFromContext(ctx) {
		return c.mintBackground(ctx)
	}
	return "", errors.New("hub: no credential for this call")
}

// mintBackground returns the plugin's own credential, minted from a hub that authenticates
// the request by the pod's address: five minutes valid, cached, and re-minted before it
// expires rather than after. It acts only for the groups the chart lists under
// plugin.groupAccess, which is what the hub hands a plugin-kind caller.
//
// The token is never logged and never appears in an error: the text here names the
// failure, not the credential.
func (c *HTTPClient) mintBackground(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.bgToken != "" && c.now().Before(c.bgExpiresAt.Add(-backgroundRenewBefore)) {
		return c.bgToken, nil
	}

	var res struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expiresAt"`
	}
	// No credential on the call that asks for one: this is the one request the plugin
	// makes as itself.
	if err := c.transport.PostJSON(ctx, "", credentialsPath, nil, &res); err != nil {
		// Typed, not just wrapped: the failure's status belongs to the credential
		// endpoint, and a caller must be able to tell it from the hub answering
		// about the resource it actually asked for.
		return "", &CredentialError{Err: err}
	}
	if res.Token == "" {
		return "", &CredentialError{Err: errors.New("no token in the answer")}
	}
	expiresAt, err := time.Parse(time.RFC3339, res.ExpiresAt)
	if err != nil {
		return "", fmt.Errorf("hub background credential expiry: %w", err)
	}

	c.bgToken, c.bgExpiresAt = res.Token, expiresAt
	return c.bgToken, nil
}

// -- listing ------------------------------------------------------------------------

// listPage is the envelope every paginated hub list answers with. (Invocations name
// theirs differently — see invocationsSince.)
type listPage[T any] struct {
	Items      []T `json:"items"`
	Total      int `json:"total"`
	Page       int `json:"page"`
	PageSize   int `json:"pageSize"`
	TotalPages int `json:"totalPages"`
}

// listAll reads a hub collection to the end. One page of it is a part of the truth, and
// a wizard that lists only the first 200 triggers would tell an admin their install has
// fewer than it does, so the pages are followed until the answer says there are no more
// — an empty page stops too, in case a hub is ever behind on its own page count.
func listAll[T any](ctx context.Context, c *HTTPClient, path string, query url.Values) ([]T, error) {
	var out []T
	for page := 1; ; page++ {
		q := cloneQuery(query)
		q.Set("page", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(listPageSize))

		var resp listPage[T]
		if err := c.get(ctx, path, q, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Items...)
		if len(resp.Items) == 0 || page >= resp.TotalPages {
			return out, nil
		}
	}
}

// cloneQuery copies a caller's filters so setting the page on them cannot write into a
// url.Values the caller still holds.
func cloneQuery(q url.Values) url.Values {
	out := url.Values{}
	for k, vs := range q {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

// ListPersonas, ListAgents and ListConnectors all read a collection whose items name
// themselves with an id and a display name, which is what a Ref is.

func (c *HTTPClient) ListAgents(ctx context.Context) ([]Ref, error) {
	// A trigger's agentRef is the agent's id (ruling C3), so ID is the half a caller
	// wires; Name is the display name the console shows.
	return listAll[Ref](ctx, c, "/api/v1/agents", nil)
}

// -- runs ---------------------------------------------------------------------------

// invocationItem is one invocation as the hub lists it, reduced to what a run of the
// plugin's work list is made of.
type invocationItem struct {
	ID        string          `json:"id"`
	AgentName string          `json:"agentName"`
	Status    string          `json:"status"`
	Connector string          `json:"connector"`
	EventID   string          `json:"eventId"`
	StartTime time.Time       `json:"startTime"`
	EndTime   *time.Time      `json:"endTime"`
	Task      *invocationTask `json:"task"`
}

// invocationTask is the task an invocation was one attempt at: while the hub still retries
// it, the invocation carries the latest attempt and the task says the work is not over.
type invocationTask struct {
	Status   string `json:"status"`
	RunState string `json:"runState"`
}

// Runs reads the runs the hub recorded as the query asks and assembles them into the
// work list's shape: the invocation for the identity and the timing, the event behind it
// for the issue or pull request it was about, and — when the query asks for costs — the
// token metrics for what it cost.
//
// The scope is the agent set and nothing else: one listing of the invocations since the
// moment is read — every page of it — and kept down to the invocations whose agent is
// in the set, so a plugin with three agents reads one listing instead of three filtered
// pages. A query naming no agent names nothing to read and asks the hub nothing.
//
// The events behind the runs are read in parallel, and the cost metrics alongside them:
// one page is 200 runs, and a page that waits for each read in turn is a page that takes
// as long as the hub has round trips.
func (c *HTTPClient) Runs(ctx context.Context, q RunsQuery) ([]work.Run, error) {
	agents := uniqueIDs(q.Agents)
	if len(agents) == 0 {
		return []work.Run{}, nil
	}
	want := make(map[string]bool, len(agents))
	for _, id := range agents {
		want[id] = true
	}

	invocations, err := c.invocationsSince(ctx, q.Since)
	if err != nil {
		return nil, err
	}

	// Keep this set of agents' runs, and collect the distinct events behind them: one
	// event can start several runs — one trigger matching several agents, or the same
	// event retried — and its payload is the same read every time, so it is read once
	// for all of them. The dedup by invocation id answers the repeats a shifting
	// newest-first page can hand back: the same run in two rows would be work counted
	// twice — its event read twice and its cost counted in twice as many places as it
	// was earned.
	kept := make([]invocationItem, 0, len(invocations))
	eventIDs := make([]string, 0, len(invocations))
	seenEvent := make(map[string]bool, len(invocations))
	seenInvocation := make(map[string]bool, len(invocations))
	for _, inv := range invocations {
		if !want[inv.AgentName] || seenInvocation[inv.ID] {
			continue
		}
		seenInvocation[inv.ID] = true
		kept = append(kept, inv)
		if inv.EventID != "" && !seenEvent[inv.EventID] {
			seenEvent[inv.EventID] = true
			eventIDs = append(eventIDs, inv.EventID)
		}
	}

	// The subject cache is asked before the hub is: an event the plugin has already read
	// has its answer at home, and the ~20 KB payload behind it is not worth fetching a
	// second time. A cache that cannot be read is logged and skipped — the hub then
	// answers for every event, which is exactly the old behaviour, never a failed read.
	subjects := make(map[string]forge.Subject, len(eventIDs))
	toFetch := eventIDs
	if q.Cache != nil && len(eventIDs) > 0 {
		cached, err := q.Cache.Subjects(ctx, eventIDs)
		if err != nil {
			log.Printf("hub: subject cache read: %v", err)
		} else {
			for id, subject := range cached {
				subjects[id] = subject
			}
			toFetch = make([]string, 0, len(eventIDs))
			for _, id := range eventIDs {
				if _, ok := cached[id]; !ok {
					toFetch = append(toFetch, id)
				}
			}
		}
	}
	// newSubjects holds only what this call read from the hub — including the zero
	// subjects of 404s, whose answer is final too — and is what the cache is offered.
	newSubjects := make(map[string]forge.Subject, len(toFetch))

	// The event payloads and, when the caller's page shows costs, the token metrics are
	// read together rather than in turn. The metrics answer for the whole window in one
	// call, so a page that read them after its events paid for a round trip it could
	// have had for free — and a page that shows no cost never asks for them at all.
	readCtx, cancelReads := context.WithCancel(ctx)
	defer cancelReads()

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		costs   map[string]tokenRow
		readErr error
	)

	if q.Costs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A hub that cannot answer for its metrics is costsByEvent's to swallow: a work
			// list without costs is a shorter truth than no work list at all.
			costs = c.costsByEvent(readCtx)
		}()
	}

	// A semaphore rather than a goroutine per event: a page of distinct events is up to
	// a page of runs, and a hub is not obliged to answer a hundred reads at once.
	sem := make(chan struct{}, maxConcurrentEventReads)
	for _, eventID := range toFetch {
		wg.Add(1)
		go func(eventID string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-readCtx.Done():
				return
			}

			subject, err := c.subjectForEvent(readCtx, eventID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if readErr == nil {
					readErr = err
				}
				// One unanswered event still fails the page. A hub that answered with a
				// status answers quickly, so the other reads go on and their final answers
				// are cached for the next page. A hub that did not answer at all would make
				// every waiting read sit out its timeout, so those reads stop instead.
				var se *StatusError
				if !errors.As(err, &se) {
					cancelReads()
				}
				return
			}
			subjects[eventID] = subject
			newSubjects[eventID] = subject
		}(eventID)
	}
	wg.Wait()

	// A failed event does not make the subjects already read untrustworthy. Offer
	// them to the cache before returning the failure so the next page can use them.
	// A cache that cannot be written is logged and let go; it does not change the read's result.
	if q.Cache != nil && len(newSubjects) > 0 {
		if err := q.Cache.PutSubjects(ctx, newSubjects, time.Now()); err != nil {
			log.Printf("hub: subject cache write: %v", err)
		}
	}

	// One unanswered event still fails the page; the cache above preserves what
	// this attempt learned without turning that failure into a successful read.
	if readErr != nil {
		return nil, readErr
	}

	runs := make([]work.Run, 0, len(kept))
	for _, inv := range kept {
		run := work.Run{
			ID:        inv.ID,
			Agent:     inv.AgentName,
			Status:    inv.Status,
			Connector: inv.Connector,
			Start:     inv.StartTime,
			End:       inv.EndTime,
		}
		// A failed attempt is not a finished run while the hub still retries the task
		// behind it: the runState names what the task is doing, and anything else the hub
		// reports for a pending or claimed task — claimed is a worker on it right now —
		// is still work in progress.
		if inv.Task != nil && (inv.Task.Status == "pending" || inv.Task.Status == "claimed") {
			run.Status = work.StatusRunning
			if inv.Task.RunState == work.StatusQueued || inv.Task.RunState == work.StatusRunning {
				run.Status = inv.Task.RunState
			}
		}
		if inv.EventID != "" {
			// The read either answered or failed the call above; an event the hub no longer
			// holds is the zero subject its 404 left in this map.
			run.Subject = subjects[inv.EventID]
			if row, ok := costs[inv.EventID]; ok {
				run.CostUSD = row.CostUSD
				run.CostKnown = row.CostReported
			}
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// uniqueIDs is a list of ids with the repeats and the empty ones taken out, in the order
// the caller named them. A caller that named the same agent twice would otherwise read
// that agent's invocations twice and learn nothing new from the second read.
func uniqueIDs(in []string) []string {
	var out []string
	seen := make(map[string]bool, len(in))
	for _, id := range in {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// invocationsSince reads the hub's invocation listing since a moment, every page of it:
// one listing, not one per agent — the caller keeps the pages down to its own set of
// agents afterwards.
//
// The envelope names its list "invocations" rather than "items" — the one collection
// that does — which is why this is its own loop rather than another use of listAll. The
// repeats a shifting newest-first page can answer with are answered by the invocation id
// in Runs, which sees every page and can dedup across them.
func (c *HTTPClient) invocationsSince(ctx context.Context, since time.Time) ([]invocationItem, error) {
	var out []invocationItem
	for page := 1; ; page++ {
		q := url.Values{
			"since":    {since.UTC().Format(time.RFC3339)},
			"page":     {strconv.Itoa(page)},
			"pageSize": {strconv.Itoa(listPageSize)},
		}
		var resp struct {
			Invocations []invocationItem `json:"invocations"`
			TotalPages  int              `json:"totalPages"`
		}
		if err := c.get(ctx, "/api/v1/invocations", q, &resp); err != nil {
			return nil, err
		}
		for _, inv := range resp.Invocations {
			out = append(out, inv)
		}
		if len(resp.Invocations) == 0 || page >= resp.TotalPages {
			return out, nil
		}
	}
}

// subjectForEvent reads what one event was about.
//
// An event past retention answers 404: the hub no longer has the payload, so nothing
// here can say what the run was about. With no subject to link to, work.Build drops the
// run from the work view — a reader could not open anything a zero subject names. The
// caller caches that zero as the final answer it is.
//
// blocked: AInsel addition 2 (durable run subject) — once the hub keeps a run's subject
// past the event's retention, a run whose event is gone keeps its place in the work
// view instead of dropping out of it.
func (c *HTTPClient) subjectForEvent(ctx context.Context, eventID string) (forge.Subject, error) {
	var ev struct {
		Payload json.RawMessage `json:"payload"`
	}
	err := c.get(ctx, "/api/v1/events/"+url.PathEscape(eventID), nil, &ev)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return forge.Subject{}, nil
	}
	if err != nil {
		return forge.Subject{}, err
	}

	subject, _ := forge.SubjectFromEvent(eventTypeFromPayload(ev.Payload), ev.Payload)
	return subject, nil
}

// blocked: AInsel addition 2 (durable run subject) — the hub stores an event's type in
// its webhook headers and serves neither the header nor a subject, so until it serves
// one the type has to be inferred from the payload's shape.
//
// eventTypeFromPayload is that inference: which of GitHub's keys the payload carries
// says which event it came from. The blur Forgejo has — a comment on a pull request
// carrying pull_request too — does not exist here: GitHub puts no top-level
// pull_request on an issue_comment, even one written on a pull request (it marks the
// pull inside the issue instead), so a comment reads as a comment and
// forge.SubjectFromEvent decides from the marker whether it is about a pull.
func eventTypeFromPayload(payload []byte) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return ""
	}
	_, hasIssue := fields["issue"]
	_, hasComment := fields["comment"]
	_, hasPull := fields["pull_request"]

	switch {
	case hasPull:
		// pull_request and its family (pull_request_review, pull_request_review_comment)
		// all carry the pull itself, and forge.SubjectFromEvent reads them the same way.
		return "pull_request"
	case hasIssue && hasComment:
		return "issue_comment"
	case hasIssue:
		return "issues"
	default:
		// A push, a release, anything else: forge.SubjectFromEvent has no reading for
		// it and says so.
		return ""
	}
}

// tokenRow is one event's measured tokens, as the metrics endpoint reports them.
type tokenRow struct {
	Event        string  `json:"event"`
	CostUSD      float64 `json:"costUsd"`
	CostReported bool    `json:"costReported"`
}

// costsByEvent reads the last seven days of token metrics and indexes them by event id.
//
// A hub that cannot answer this — no log store yet, an observability outage — is answered
// with no costs rather than with a failed run list: a run's cost is unknown for anything
// older than this window anyway, and a work list without costs is a shorter truth than
// no work list at all.
func (c *HTTPClient) costsByEvent(ctx context.Context) map[string]tokenRow {
	var resp struct {
		Rows []tokenRow `json:"rows"`
	}
	if err := c.get(ctx, "/api/v1/observability/metrics/tokens/by-event",
		url.Values{"range": {costRange}}, &resp); err != nil {
		return nil
	}
	rows := make(map[string]tokenRow, len(resp.Rows))
	for _, row := range resp.Rows {
		rows[row.Event] = row
	}
	return rows
}
