package sessionmetric

import (
	"fmt"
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

// Input is the input of a query.
type Input = metric.Input

// Labels are the labels whose values a scope lists (BEP-1097). No `backendai_` label is one.
func Labels() []string { return []string{"container_metric_name", "value_type"} }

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
	// PartialDeployments says the acting user reads only the replicas without a session of
	// Deployments in the scope. Without it the user reads those of every deployment.
	PartialDeployments bool
	Deployments        []entity.DeploymentID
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
	out = append(out, readable(g)...)
	switch s.Kind {
	case ScopeAgent, ScopeResourceGroup, ScopeGlobal:
		// A node series has no project; a replica without a session has no session.
		out = append(out, metric.Condition{Label: metric.LabelProject, Operator: metric.NotEqual})
	case ScopeSession, ScopeDeployment, ScopeUser, ScopeProject, ScopeDomain:
	}
	return out
}

// readable are the conditions that limit a query to what the acting user reads in the scope. A
// series of a replica without a session has no session id and has its deployment id as
// LabelSessionlessDeployment. An empty alternative of a pattern matches a series with no such
// label.
func readable(g Grant) []metric.Condition {
	sessions, deployments := texts(g.Sessions), texts(g.Deployments)
	condition := func(label string, op metric.Operator, value string) metric.Condition {
		return metric.Condition{Label: label, Operator: op, Value: value}
	}
	oneOf := func(label string, ids []string) metric.Condition {
		return condition(label, metric.Regexp, strings.Join(ids, "|"))
	}
	switch {
	case !g.Partial && !g.PartialDeployments:
		return nil
	case !g.Partial && len(deployments) == 0:
		return []metric.Condition{condition(metric.LabelSession, metric.NotEqual, "")}
	case !g.Partial:
		return []metric.Condition{oneOf(metric.LabelSessionlessDeployment, append(deployments, ""))}
	case len(sessions) == 0 && !g.PartialDeployments:
		// Only series with no session id have the label. A condition on the session label would
		// refuse a query that has its own matcher on it.
		return []metric.Condition{condition(metric.LabelSessionlessDeployment, metric.NotEqual, "")}
	case len(sessions) == 0 && len(deployments) == 0:
		return []metric.Condition{oneOf(metric.LabelSession, []string{noSessionID})}
	case len(sessions) == 0:
		return []metric.Condition{oneOf(metric.LabelSessionlessDeployment, deployments)}
	case !g.PartialDeployments:
		return []metric.Condition{oneOf(metric.LabelSession, append(sessions, ""))}
	case len(deployments) == 0:
		return []metric.Condition{oneOf(metric.LabelSession, sessions)}
	default:
		return []metric.Condition{
			oneOf(metric.LabelSession, append(sessions, "")),
			oneOf(metric.LabelSessionlessDeployment, append(deployments, "")),
		}
	}
}

func texts[T fmt.Stringer](ids []T) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// Invalid is the error of a query that cannot run (400).
func Invalid(msg string) error { return metric.Invalid(entity.SessionKind{}.Type(), msg) }

// Forbidden is the error of a scope only an acting user that reads every session may query.
func Forbidden() error { return metric.Forbidden(entity.SessionKind{}.Type()) }

// NewReadOperation is the READ of the sessions of kind for a query of their metrics. kind is
// session or deployment.
func NewReadOperation(kind ScopeKind) rbac.Operation {
	return rbac.Operation{
		EntityType: entity.Type(kind), Permission: rbac.PermissionRead,
		ActionName: "read_session_metrics", CodeOperation: errcode.Read,
	}
}
