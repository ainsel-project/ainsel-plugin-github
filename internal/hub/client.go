package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// hubTimeout is the ceiling on one hub call. A plugin's request usually comes from
// the console through the hub, so a hub that has stopped answering has to be given up
// on by the caller — nothing else is going to notice it hanging.
const hubTimeout = 10 * time.Second

const (
	maxGetRetries     = 3
	defaultRetryDelay = time.Second
	maxRetryDelay     = 5 * time.Second
)

// Transport is how the plugin reaches the hub's API: the same API the console uses,
// with whatever credential the caller's request arrived with.
//
// It is the plumbing rather than the contract — Client is the contract, and
// HTTPClient is the Client built on this transport. A nil Transport is a valid one —
// it means there is no hub to call, which is how a plugin started outside the
// cluster looks. Callers check for nil and skip the call; calling through a nil
// Transport is a bug, not a slow path.
type Transport struct {
	// BaseURL is the hub's address, from HUB_URL: http://hub:8080 inside the
	// cluster, where the plugin and the hub share a namespace.
	BaseURL string

	// HTTP is the underlying client. It carries a timeout, so a call cannot outlive
	// the patience of whoever is waiting on the plugin.
	HTTP *http.Client

	// sleep is the retry wait. Tests replace it so they do not wait for the hub.
	sleep func(ctx context.Context, d time.Duration) error
}

// NewTransport builds the transport for a hub's address. An empty address means there
// is no hub — the plugin is on its own — and no transport comes back, which is how
// every caller learns to skip the call instead of failing it.
func NewTransport(baseURL string) *Transport {
	if baseURL == "" {
		return nil
	}
	return &Transport{
		BaseURL: baseURL,
		HTTP:    &http.Client{Timeout: hubTimeout},
		sleep:   sleepContext,
	}
}

// StatusError is the hub answering with a status that is not a success. The code is
// the part worth having: "you may not see this" and "the hub is down" are different
// answers, and a plugin has to be able to tell them apart.
//
// Message is the hub's own explanation — the "error" field of the body it answered a
// failure with, capped at statusMessageLimit bytes. It is what lets a setup or work
// failure say what the hub actually said instead of only what status it had. A hub that
// answered a failure with no such body leaves it empty. It never carries a credential:
// a credential travels in a request header, and this is the answer's body.
type StatusError struct {
	Code    int
	Message string
}

// statusMessageLimit caps the message kept off a failure body: enough to say what went
// wrong, never enough for a hub that floods to fill an error, a log line or a response.
const statusMessageLimit = 4 << 10

// CredentialError names a failure of the plugin's own background credential: the
// mint that authenticates a WithBackground call did not answer. It wraps whatever
// the credential endpoint failed with — and that matters because the wrapped
// error can itself be a *StatusError whose code belongs to the credential
// endpoint, not to the resource the caller was trying to reach. A caller that
// reads a wrapped 404 as "the resource is gone" would believe the wrong thing;
// anything carrying this type is a failure of the credential, never of the
// resource behind it.
type CredentialError struct {
	Err error
}

func (e *CredentialError) Error() string { return "hub background credential: " + e.Err.Error() }

func (e *CredentialError) Unwrap() error { return e.Err }

// DeleteAlreadyGone reports whether a failed delete means the resource itself is
// gone: the hub answered the delete with a bare 404. A failure carrying
// CredentialError never counts — its 404 (or any other status) belongs to the
// credential endpoint, not to the resource — which is exactly the confusion
// that orphaned resources on a live deploy: every delete failed on the mint,
// and read as "already gone" it would have looked like a finished removal.
func DeleteAlreadyGone(err error) bool {
	var ce *CredentialError
	if errors.As(err, &ce) {
		return false
	}
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("hub returned %d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("hub returned %d", e.Code)
}

// IsNotFound says whether a hub read answered that the resource is not there — the
// answer that lets a reconcile pass tell "this is gone, and the row says what it
// takes to rebuild it" from "cannot tell, so leave it alone". A failure of the
// plugin's own background credential is never that: its status belongs to the
// credential endpoint, not to the resource behind it (see CredentialError).
func IsNotFound(err error) bool {
	var ce *CredentialError
	if errors.As(err, &ce) {
		return false
	}
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

// hubFailureMessage reads the hub's own explanation off a failure body: its "error"
// field, capped. A body that is not JSON, or is JSON without that field, is what a
// proxy or gateway in front of the hub answers with — and its raw text is the only
// explanation there is, so a capped snippet of it is what the caller gets rather than
// an empty message. That snippet is collapsed to one line: this text lands in log lines
// and in the wizard's error message, where an indented HTML page would bury the status.
func hubFailureMessage(body io.Reader) string {
	// Read a little past the cap so the JSON around a field that is at the cap still
	// parses; the message itself is cut at the cap.
	raw, err := io.ReadAll(io.LimitReader(body, 2*statusMessageLimit))
	if err != nil {
		return ""
	}
	var parsed struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil && parsed.Error != "" {
		return capMessage(parsed.Error)
	}
	// Not JSON, or JSON with no error field: keep the raw text as the answer, but
	// collapsed to one line — every run of whitespace becomes a single space, so a
	// gateway's indented page reads as one message instead of as a stack of them.
	// An empty or whitespace-only body is still silence, not a message.
	if snippet := strings.Join(strings.Fields(string(raw)), " "); snippet != "" {
		return capMessage(snippet)
	}
	return ""
}

// capMessage cuts a message at the cap without leaving half a UTF-8 rune behind.
func capMessage(s string) string {
	if len(s) > statusMessageLimit {
		return strings.ToValidUTF8(s[:statusMessageLimit], "")
	}
	return s
}

// GetJSON gets one path from the hub's API and decodes the JSON it answers with into
// out. The credential is the one that came with the request, sent as a bearer token,
// so the hub sees exactly what the caller behind it would have — no more. An empty
// credential sends no Authorization header, which is a call the hub will refuse.
//
// Anything the hub answers with that is not a success comes back as a *StatusError;
// a hub that cannot be reached, or that answers with something that is not the JSON it
// promised, comes back as a plain error. out may be nil to check reachability only.
func (c *Transport) GetJSON(ctx context.Context, credential, path string, query url.Values, out any) error {
	return c.do(ctx, http.MethodGet, credential, path, query, nil, out)
}

// PostJSON posts a body to one path of the hub's API and decodes the JSON the hub
// answers with into out. The body is sent as JSON; a nil body posts nothing, which is
// what the endpoints that take no body (the plugin's own credential mint) want.
//
// The same credential rules and the same error shapes apply as on GetJSON. out may be
// nil when the answer is only the status — a create whose result the caller does not
// need, for instance.
func (c *Transport) PostJSON(ctx context.Context, credential, path string, body, out any) error {
	return c.do(ctx, http.MethodPost, credential, path, nil, body, out)
}

// PutJSON writes a body to one path of the hub's API with PUT — the verb AInsel's
// agent update takes — and decodes the JSON the hub answers with into out. Like
// PostJSON the body is sent as JSON and out may be nil; the hub's own update is
// patch-shaped (an absent field is left alone), so a caller that sends only the
// half it means to change changes only that half.
//
// The same credential rules and the same error shapes apply as on GetJSON.
func (c *Transport) PutJSON(ctx context.Context, credential, path string, body, out any) error {
	return c.do(ctx, http.MethodPut, credential, path, nil, body, out)
}

// DeleteJSON sends a DELETE to one path of the hub's API — the verb that removes
// a resource by id. There is no body and no decoded answer: the status is the
// whole result. The same credential rules and the same error shapes apply as on
// GetJSON and PostJSON.
func (c *Transport) DeleteJSON(ctx context.Context, credential, path string) error {
	return c.do(ctx, http.MethodDelete, credential, path, nil, nil, nil)
}

// do builds and sends a request with the credential, turning the answer into
// either a decoded body or an error. A read may retry a rate-limited answer, but
// a write is never repeated because repeating it could repeat the operation.
func (c *Transport) do(ctx context.Context, method, credential, path string, query url.Values, body, out any) error {
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return fmt.Errorf("hub base URL %q: %w", c.BaseURL, err)
	}
	// Joining rather than concatenating keeps a base URL that carries a path
	// prefix intact, and a path or query that needs escaping arrives as asked.
	target := base.JoinPath(path)
	target.RawQuery = query.Encode()

	// A posted body is marshalled here rather than by the caller: the hub speaks
	// JSON, and a caller that had to marshal itself would only be repeating this.
	var raw []byte
	if body != nil {
		raw, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("hub request body for %s: %w", path, err)
		}
	}

	attempts := 1
	if method == http.MethodGet {
		attempts = maxGetRetries + 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
		var payload io.Reader
		if body != nil {
			payload = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, target.String(), payload)
		if err != nil {
			return fmt.Errorf("hub request for %s: %w", path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}

		res, err := c.HTTP.Do(req)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			// The text of a transport error names the URL, which is the hub's address
			// and the path — never the credential, which travels in a header.
			return fmt.Errorf("hub request for %s: %w", path, err)
		}

		// 2xx is the success band, not 200 alone: an API that answers 204 or 206 is
		// still answering.
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			retryAfter := res.Header.Get("Retry-After")
			statusErr := &StatusError{Code: res.StatusCode, Message: hubFailureMessage(res.Body)}
			_ = res.Body.Close()
			retryable := res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable
			if method == http.MethodGet && retryable && attempt+1 < attempts {
				if err := ctx.Err(); err != nil {
					return err
				}
				sleep := c.sleep
				if sleep == nil {
					sleep = sleepContext
				}
				if err := sleep(ctx, retryDelay(retryAfter)); err != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					return err
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				continue
			}
			return statusErr
		}
		if out == nil {
			_ = res.Body.Close()
			return nil
		}
		err = json.NewDecoder(res.Body).Decode(out)
		_ = res.Body.Close()
		if err != nil {
			return fmt.Errorf("hub response for %s: %w", path, err)
		}
		return nil
	}
	return nil
}

// retryDelay reads the integer seconds a hub offers in Retry-After. A missing
// or invalid value leaves a one-second wait, and no single wait exceeds five seconds.
func retryDelay(value string) time.Duration {
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 0 {
		return defaultRetryDelay
	}
	if seconds > int(maxRetryDelay/time.Second) {
		return maxRetryDelay
	}
	return time.Duration(seconds) * time.Second
}

// sleepContext waits for a retry without outliving the call that started it.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
