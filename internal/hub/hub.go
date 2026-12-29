package hub

import (
	"context"
	"time"

	"github.com/ainsel-project/ainsel-plugin-github/internal/forge"
	"github.com/ainsel-project/ainsel-plugin-github/internal/work"
)

// Client is the hub as this plugin needs it: the agents of the observed groups and
// the runs of those agents, both read as the caller on the context
// (WithCredential) so the hub answers with exactly what that caller may see.
// HTTPClient is the one that talks to a real hub, Fake the one the tests hand
// them.
type Client interface {
	// Runs lists the runs the hub recorded as the query asks — each with the issue
	// or pull request it was about and, when the query asked for costs, what it
	// cost. One listing of the invocations since the window is read, kept down to
	// the agents the query names; a query naming no agent names nothing to read
	// and returns no runs.
	Runs(ctx context.Context, q RunsQuery) ([]work.Run, error)

	// ListAgents returns the agents the caller can see, each with the group it
	// lives in by name: the read path picks the agents to read by the group names
	// it observes, so a caller who cannot read a group is not handed its agents at
	// all.
	ListAgents(ctx context.Context) ([]Ref, error)
}

// SubjectCache keeps what each event was about, so an event is read from the hub once.
// The plugin's own store implements it: an event's subject is derived from a payload
// that never changes, so the answer belongs to the plugin, not to the hub's retention.
//
// Both halves are allowed to fail: a cache that cannot be read means everything is
// fetched, a cache that cannot be written is logged. Neither fails a Runs.
type SubjectCache interface {
	Subjects(ctx context.Context, eventIDs []string) (map[string]forge.Subject, error)
	PutSubjects(ctx context.Context, subjects map[string]forge.Subject, readAt time.Time) error
}

// RunsQuery names the reads one Runs call is prepared to make. It is a struct rather
// than a list of parameters because the reads are not independent: which agents are
// read decides what the hub is asked at all, whether costs are read decides whether a
// second endpoint is asked, and the cache decides how much of the first is asked again.
type RunsQuery struct {
	// Agents are the agent ids whose runs to keep: the invocations listing is read
	// once for the window and kept down to this set; none → no runs.
	Agents []string

	// Since is how far back to read.
	Since time.Time

	// Costs says whether to read the token cost metrics. False leaves every run's cost
	// unknown — the now page shows work that has not finished, where a cost is not
	// asked for and the endpoint is not worth a round trip.
	Costs bool

	// Cache is where the subjects of already-read events are kept and read back, so
	// an event is fetched from the hub at most once. Nil means there is no cache: the
	// hub answers for every event, as it always did.
	Cache SubjectCache
}

// Ref is one AInsel resource reduced to what the plugin does with it: the id to act
// on it by and the name to show or refer to it with.
//
// The tags are the hub's list items' field names: a Ref is what an item is decoded
// into, with everything the plugin does not use left off.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	// GroupName and GroupID are where the resource lives. The agents list carries
	// them, and the work read path picks the agents to read by group NAME — a
	// caller who cannot read a group is not handed its agents at all, so a group
	// the caller may not see is simply absent from a list read as that caller.
	// Every other list leaves both empty.
	GroupName string `json:"groupName,omitempty"`
	GroupID   string `json:"groupId,omitempty"`
}
