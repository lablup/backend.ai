package sessionlog

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// ScopeKind is the kind of the entity whose session logs a query reads.
type ScopeKind string

// The kinds of scope. ScopeGlobal has no entity.
const (
	ScopeSession    ScopeKind = "session"
	ScopeDeployment ScopeKind = "deployment"
	ScopeUser       ScopeKind = "user"
	ScopeProject    ScopeKind = "project"
	ScopeDomain     ScopeKind = "domain"
	ScopeGlobal     ScopeKind = "global"
)

// Scope is what a query reads.
type Scope struct {
	Kind ScopeKind
	ID   uuid.UUID
}

// Runtime is the entity of the scope in the permission graph.
func (s Scope) Runtime() entity.RuntimeID {
	return entity.RuntimeID{Type: entity.Type(s.Kind), UUID: s.ID}
}

// label is the name of the label the lines of the scope carry, empty for ScopeGlobal.
func (s Scope) label() string {
	switch s.Kind {
	case ScopeSession:
		return logquery.LabelSession
	case ScopeDeployment:
		return logquery.LabelDeployment
	case ScopeUser:
		return logquery.LabelUser
	case ScopeProject:
		return logquery.LabelProject
	case ScopeDomain:
		return logquery.LabelDomain
	case ScopeGlobal:
	}
	return ""
}

// Input is the input of a query.
type Input struct {
	Filter logquery.Filter
	// Replicas limit the lines to those of these replicas, every line when empty. The permission
	// decision reads what tells their lines (Grant.Replicas).
	Replicas []deploymententity.ReplicaID
	// Order is logquery.OldestFirst when empty.
	Order logquery.Order
	// Limit is the most lines of a page, nil for the default of the server.
	Limit *int
	// Cursor is the cursor of the last line of the previous page, empty to read from the start.
	Cursor string
}

// order is Order with its default.
func (in Input) order() logquery.Order {
	if in.Order == "" {
		return logquery.OldestFirst
	}
	return in.Order
}

// Validate checks the fields that need no cursor and no data.
func (in Input) Validate() error {
	f := in.Filter
	if !storable(f.Since) || !storable(f.Until) {
		return Invalid("the time range is outside the years 1 to 9999")
	}
	if f.Since != nil && f.Until != nil && f.Since.After(*f.Until) {
		return Invalid("the start of the time range is after its end")
	}
	switch f.Stream {
	case "", logquery.StreamStdout, logquery.StreamStderr:
	default:
		return Invalid("the stream is stdout or stderr")
	}
	switch in.order() {
	case logquery.OldestFirst, logquery.NewestFirst:
	default:
		return Invalid("the order is oldest_first or newest_first")
	}
	if in.Limit != nil && *in.Limit < 1 {
		return Invalid("the number of lines is 1 or more")
	}
	return nil
}

// maxYear is the last year of a time a query reads.
const maxYear = 9999

// storable reports whether the database takes t, nil included.
func storable(t *time.Time) bool {
	if t == nil {
		return true
	}
	year := t.UTC().Year()
	return year >= 1 && year <= maxYear
}

// Line is one line of an answer.
type Line struct {
	// Time is nil when the store does not know it.
	Time      *time.Time
	SessionID entity.SessionID
	KernelID  entity.KernelID
	// Stream is empty when the store does not know it.
	Stream logquery.Stream
	Body   string
	// ReplicaID is zero for a line of no replica and of a replica that is not recorded.
	ReplicaID deploymententity.ReplicaID
	// Pod tells the replica of a line of a replica without a session, zero for any other line.
	Pod PodKey
	// Cursor reads on after this line.
	Cursor string
}

// PodKey is what a replica without a session is recorded by: its group and the id the execution
// environment has for it.
type PodKey struct {
	Group     replicagroup.ReplicaGroupID
	RuntimeID string
}

// LineKeys are what tells the replicas of the lines of a page, each one once.
type LineKeys struct {
	Sessions []entity.SessionID
	Pods     []PodKey
}

// LineReplicas are the replicas of LineKeys. A key of no recorded replica is not in them.
type LineReplicas struct {
	Sessions map[entity.SessionID]deploymententity.ReplicaID
	Pods     map[PodKey]deploymententity.ReplicaID
}

// ReplicaTargets are what tells the lines of the replicas a query names: the sessions of those
// that run as a session and the runtime ids of those that run without one. Empty for replicas
// that are not recorded or have no line yet.
type ReplicaTargets struct {
	Sessions   []entity.SessionID
	RuntimeIDs []string
}

// None reports that no line is of the replicas.
func (t ReplicaTargets) None() bool { return len(t.Sessions) == 0 && len(t.RuntimeIDs) == 0 }

// condition limits a query to the lines of the replicas. It is never left out: with none it is
// the nil UUID as the session, which no line has.
func (t ReplicaTargets) condition() logquery.Condition {
	sessions := logquery.Condition{Label: logquery.LabelSession}
	for _, id := range t.Sessions {
		sessions.Values = append(sessions.Values, id.String())
	}
	runtimes := logquery.Condition{Label: logquery.LabelRuntime, Values: t.RuntimeIDs}
	switch {
	case len(sessions.Values) > 0 && len(runtimes.Values) > 0:
		sessions.Or = &runtimes
	case len(runtimes.Values) > 0:
		return runtimes
	case len(sessions.Values) == 0:
		sessions.Values = []string{uuid.Nil.String()}
	}
	return sessions
}

// Result is one page of the lines of a query.
type Result struct {
	Lines       []Line
	HasNextPage bool
}

// Request is what the permission decision decides.
type Request struct {
	Scope Scope
	// Since and Until are those of the input, nil when not sent.
	Since, Until *time.Time
	// Kernels are those of the input, empty for the default of the scope.
	Kernels []entity.KernelID
	// Replicas are those of the input.
	Replicas []deploymententity.ReplicaID
	// MaxSessions stops the list of the sessions a user reads one by one at MaxSessions+1.
	MaxSessions int
	// MaxScanned is the most sessions of a scope decided one by one; a scope with more sessions
	// between Since and Until is rejected.
	MaxScanned int
	// MaxStoredBytes is the most bytes of the stored outputs of two or more kernels a query
	// reads; over it the query is rejected. Zero means no limit.
	MaxStoredBytes int64
}

// SessionDefaults are what a query of one session takes for the conditions its input leaves
// out. The decision reads them in its transaction.
type SessionDefaults struct {
	// MainKernels are the ids of the main kernels of the session.
	MainKernels []entity.KernelID
	// CreatedAt is when the session was created, before any output of it. It does not change when
	// the session restarts.
	CreatedAt time.Time
	// EndedAt is nil for a session that has not ended.
	EndedAt *time.Time
}

// Grant is what the decision of a Request allows.
type Grant struct {
	// Partial says the acting user reads only the sessions of Sessions in the scope.
	Partial  bool
	Sessions []entity.SessionID
	// PartialDeployments says the acting user reads only the replicas without a session of
	// Deployments in the scope. Without it the user reads those of every deployment.
	PartialDeployments bool
	Deployments        []entity.DeploymentID
	// Defaults is set for the session scope only.
	Defaults *SessionDefaults
	// Stored is the stored output of the kernels the query of one session reads, by creation
	// time, then by the rank in the session and the id. Only a session migrated from v1 has one.
	// A query with any is answered from it alone.
	Stored []StoredLog
	// Replicas is set when the query names replicas.
	Replicas *ReplicaTargets
}

// StoredLog is the whole output of a kernel, kept with the kernel. Its lines have no time and no
// stream.
type StoredLog struct {
	Kernel  entity.KernelID
	Content []byte
}

// Conditions are the conditions the server adds to a query of the scope. The global scope reads
// only the lines with a project, those of sessions and of replicas without a session, as a store
// can hold the logs of nodes too.
func Conditions(s Scope, g Grant) []logquery.Condition {
	var out []logquery.Condition
	if s.Kind == ScopeGlobal {
		// A replica without a session has a project and no session.
		out = append(out, logquery.Condition{Label: logquery.LabelProject, Present: true})
	}
	if label := s.label(); label != "" {
		out = append(out, logquery.Condition{Label: label, Values: []string{s.ID.String()}})
	}
	if c, ok := readable(g); ok {
		out = append(out, c)
	}
	// A condition of its own: it narrows what the ones above allow.
	if g.Replicas != nil {
		out = append(out, g.Replicas.condition())
	}
	return out
}

// readable is the condition that limits a query to what the acting user reads in the scope, and
// false when it reads all of it. A line of a replica without a session has no session id and has
// its deployment id as LabelSessionlessDeployment, so the condition is the readable sessions or
// the readable deployments without a session.
func readable(g Grant) (logquery.Condition, bool) {
	if !g.Partial && !g.PartialDeployments {
		return logquery.Condition{}, false
	}
	sessions := logquery.Condition{Label: logquery.LabelSession, Present: !g.Partial}
	for _, id := range g.Sessions {
		sessions.Values = append(sessions.Values, id.String())
	}
	deployments := logquery.Condition{Label: logquery.LabelSessionlessDeployment, Present: !g.PartialDeployments}
	for _, id := range g.Deployments {
		deployments.Values = append(deployments.Values, id.String())
	}
	someSessions := !g.Partial || len(sessions.Values) > 0
	someDeployments := !g.PartialDeployments || len(deployments.Values) > 0
	switch {
	case someSessions && someDeployments:
		sessions.Or = &deployments
		return sessions, true
	case someDeployments:
		return deployments, true
	case !someSessions:
		// A Condition has a value: the nil UUID, which no session has.
		sessions.Values = []string{uuid.Nil.String()}
	}
	return sessions, true
}

// Invalid is the error of a query that cannot run (400).
func Invalid(msg string) error { return logquery.Invalid(entity.SessionKind{}.Type(), msg) }

// Forbidden is the error of a scope the acting user may not query.
func Forbidden() error { return logquery.Forbidden(entity.SessionKind{}.Type()) }

// NewReadOperation is the READ of the sessions of kind for a query of their logs. kind is
// session or deployment.
func NewReadOperation(kind ScopeKind) rbac.Operation {
	return rbac.Operation{
		EntityType: entity.Type(kind), Permission: rbac.PermissionRead,
		ActionName: "read_session_logs", CodeOperation: errcode.Read,
	}
}
