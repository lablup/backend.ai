package sessionmetric

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ScopeKind is the kind of the entity whose session metrics a query reads.
type ScopeKind string

// The kinds of scope. ScopeGlobal has no entity.
const (
	ScopeSession       ScopeKind = "session"
	ScopeDeployment    ScopeKind = "deployment"
	ScopeUser          ScopeKind = "user"
	ScopeProject       ScopeKind = "project"
	ScopeDomain        ScopeKind = "domain"
	ScopeAgent         ScopeKind = "agent"
	ScopeResourceGroup ScopeKind = "resource_group"
	ScopeGlobal        ScopeKind = "global"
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

// label is the name of the label the series of the scope carry, empty for ScopeGlobal.
func (s Scope) label() string {
	switch s.Kind {
	case ScopeSession:
		return metric.LabelSession
	case ScopeDeployment:
		return metric.LabelDeployment
	case ScopeUser:
		return metric.LabelUser
	case ScopeProject:
		return metric.LabelProject
	case ScopeDomain:
		return metric.LabelDomain
	case ScopeAgent:
		return metric.LabelAgent
	case ScopeResourceGroup:
		return metric.LabelResourceGroup
	case ScopeGlobal:
	}
	return ""
}

// Input is the input of a query. With Range it is a range query, and without it a query at
// Time, or now when Time is nil.
type Input struct {
	Query string
	Time  *time.Time
	Range *metric.TimeRange
	// DataSource is the data source to query. The scopes whose nodes choose one take only that
	// one.
	DataSource *datasourceentity.DataSourceID
}

// Request is what the store decides.
type Request struct {
	Scope      Scope
	DataSource *datasourceentity.DataSourceID
	// From and To are the first and the last time of the series the query reads.
	From, To time.Time
	// MaxSessions stops the list of the sessions a user reads one by one at MaxSessions+1.
	MaxSessions int
	// MaxScanned is the most sessions of a scope decided one by one; a scope with more sessions
	// between From and To is rejected.
	MaxScanned int
}

// Grant is what the decision of a Request allows.
type Grant struct {
	// Partial says the acting user reads only the sessions of Sessions in the scope.
	Partial  bool
	Sessions []entity.SessionID
	// DataSource is the data source the query runs on.
	DataSource datasourceentity.DataSourceID
}

// noSessionID is the nil UUID, which no session has: the condition of a user that reads no
// session of the scope.
const noSessionID = "00000000-0000-0000-0000-000000000000"

// Conditions are the conditions the server adds to every series selector.
func Conditions(s Scope, g Grant) []metric.Condition {
	var out []metric.Condition
	if label := s.label(); label != "" {
		out = append(out, metric.Condition{Label: label, Operator: metric.Equal, Value: s.ID.String()})
	}
	if g.Partial {
		ids := make([]string, len(g.Sessions))
		for i, id := range g.Sessions {
			ids[i] = id.UUID().String()
		}
		if len(ids) == 0 {
			// An empty value would match the series with no session label.
			ids = []string{noSessionID}
		}
		out = append(out, metric.Condition{Label: metric.LabelSession, Operator: metric.Regexp, Value: strings.Join(ids, "|")})
	}
	switch s.Kind {
	case ScopeAgent, ScopeResourceGroup, ScopeGlobal:
		out = append(out, metric.Condition{Label: metric.LabelSession, Operator: metric.NotEqual})
	case ScopeSession, ScopeDeployment, ScopeUser, ScopeProject, ScopeDomain:
	}
	return out
}

const metricField = "metric"

// Invalid is the error of a query that cannot run (400).
func Invalid(msg string) error {
	return errcode.NewField(entity.SessionKind{}.Type(), metricField, errcode.Read, errcode.InvalidInput).WithMsg(msg)
}

// Busy is the error of a user that runs as many queries as it may at once (429).
func Busy() error {
	return errcode.NewField(entity.SessionKind{}.Type(), metricField, errcode.Read, errcode.TooManyRequests).
		WithMsg("too many metric queries are running")
}

// Forbidden is the error of a scope only an acting user that reads every session may query.
func Forbidden() error {
	return errcode.NewField(entity.SessionKind{}.Type(), metricField, errcode.Read, errcode.Forbidden)
}

// DataSourceNotFound is the error of a data source that does not exist.
func DataSourceNotFound() error {
	return errcode.NewField(entity.SessionKind{}.Type(), metricField, errcode.Read, errcode.NotFound).
		WithMsg("the data source does not exist")
}

// NewReadOperation is the READ of the sessions of kind for a query of their metrics. kind is
// session or deployment.
func NewReadOperation(kind ScopeKind) rbac.Operation {
	return rbac.Operation{
		EntityType: entity.Type(kind), Permission: rbac.PermissionRead,
		ActionName: "read_session_metrics", CodeOperation: errcode.Read,
	}
}
