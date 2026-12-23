package agentmetric

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ScopeKind is the kind of the entity whose node metrics a query reads.
type ScopeKind string

// The kinds of scope. ScopeGlobal has no entity.
const (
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

// Request is what the store decides.
type Request struct {
	Scope      Scope
	DataSource *datasourceentity.DataSourceID
}

// Grant is what the decision of a Request allows.
type Grant struct {
	// DataSource is the data source the query runs on.
	DataSource datasourceentity.DataSourceID
}

// Conditions are the conditions the server adds to every series selector.
func Conditions(s Scope) []metric.Condition {
	var out []metric.Condition
	switch s.Kind {
	case ScopeAgent:
		out = append(out, metric.Condition{Label: metric.LabelAgent, Operator: metric.Equal, Value: s.ID.String()})
	case ScopeResourceGroup:
		out = append(out,
			metric.Condition{Label: metric.LabelResourceGroup, Operator: metric.Equal, Value: s.ID.String()},
			metric.Condition{Label: metric.LabelAgent, Operator: metric.NotEqual})
	case ScopeGlobal:
		out = append(out, metric.Condition{Label: metric.LabelAgent, Operator: metric.NotEqual})
	}
	return append(out,
		metric.Condition{Label: metric.LabelSession, Operator: metric.Equal},
		metric.Condition{Label: metric.LabelProject, Operator: metric.Equal})
}

// Labels are the labels whose values a scope lists (BEP-1097): those of the GPUs, and the device
// and file system of the node exporter. No `backendai_` label is one.
func Labels() []string { return []string{"gpu", "UUID", "modelName", "device", "mountpoint"} }

// Invalid is the error of a query that cannot run (400).
func Invalid(msg string) error { return metric.Invalid(entity.AgentKind{}.Type(), msg) }

// Forbidden is the error of a scope the acting user may not query.
func Forbidden() error { return metric.Forbidden(entity.AgentKind{}.Type()) }

// NewReadOperation is the READ of agents for a query of their metrics.
func NewReadOperation() rbac.Operation {
	return rbac.Operation{
		EntityType: entity.AgentKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_agent_metrics", CodeOperation: errcode.Read,
	}
}
