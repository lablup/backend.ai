package logquery

import (
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// Stream is the output of a kernel a line was written to. The empty Stream is none: a filter
// that takes both, and a line whose store does not know it.
type Stream string

// The streams.
const (
	StreamStdout Stream = "stdout"
	StreamStderr Stream = "stderr"
)

// Order is the order of the lines of an answer.
type Order string

// The orders.
const (
	OldestFirst Order = "oldest_first"
	NewestFirst Order = "newest_first"
)

// Condition limits one label of the lines a query reads: the label equals one of Values, or with
// Present it is not empty. It holds no text of the query language of a store.
type Condition struct {
	Label string
	// Values has one value or more, unless Present.
	Values []string
	// Present reads only the lines whose label is not empty. Values is not read.
	Present bool
	// Or, when set, is an alternative: a line that meets it meets this Condition too.
	Or *Condition
}

// Filter is what a user limits the lines of a query with. A field not set limits nothing.
type Filter struct {
	// Since and Until are the first and the last time of the lines.
	Since, Until *time.Time
	Kernels      []entity.KernelID
	Stream       Stream
	// Contains is text the body of a line holds: anywhere in it, inside a word too, and
	// case-sensitive. A store takes it as text, not as a pattern or a part of its query language.
	Contains string
}

// Position is how far a store was read. Only the plugin that made it reads it, and it is part of
// a cursor a client holds, so the plugin checks it as input of a client.
type Position []byte

// Query is a query of one log store.
type Query struct {
	// Conditions are the scope of the query: a line meets every one. A store applies them apart
	// from Filter, so that no text of Filter widens them.
	Conditions []Condition
	Filter     Filter
	// Order is the order of the lines of the answer. A line with no time comes before the lines
	// with a time in both orders.
	Order Order
	// After is where to read on, nil to read from the start of Order.
	After Position
	// Limit is the most lines returned.
	Limit int
	// Timeout is the longest the store runs the query.
	Timeout time.Duration
	// MaxResponseBytes limits the answer of the store.
	MaxResponseBytes int64
}

// Validate rejects a Condition with no Present and no Values or an empty one among them, which
// would widen the scope: a store reads an empty value as a line without the label. It is a fault
// of the server, not of the input of a client.
func (q Query) Validate() error {
	for _, c := range q.Conditions {
		for a := &c; a != nil; a = a.Or {
			if !a.Present && (len(a.Values) == 0 || slices.Contains(a.Values, "")) {
				return invalidCondition(a.Label)
			}
		}
	}
	return nil
}

// Line is one line of a log.
type Line struct {
	// Time is nil when the store does not know it.
	Time      *time.Time
	SessionID entity.SessionID
	KernelID  entity.KernelID
	Stream    Stream
	Body      string
	// ReplicaGroupID and RuntimeID tell the replica without a session a line is of.
	ReplicaGroupID replicagroup.ReplicaGroupID
	RuntimeID      string
	// Position reads on after this line.
	Position Position
}

// Result is what a log store answered.
type Result struct {
	// Lines are in the Order of the Query.
	Lines []Line
	// More says the store has lines after the last of Lines.
	More bool
}
