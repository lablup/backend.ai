package metrictarget

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// DataSource is the metric data source of an agent: the one set for the agent, else the default.
type DataSource struct {
	ID   datasourceentity.DataSourceID
	Name string
}

// Agent is an agent whose node metrics are scraped. Addr is the stored address of the agent,
// empty when it reported none. DataSource is nil when there is neither one of the agent nor a
// default one.
type Agent struct {
	ID              entity.AgentID
	ResourceGroupID entity.ResourceGroupID
	Addr            string
	DataSource      *DataSource
}

// Kernel is a running kernel whose session metrics are scraped at the address of its agent.
// ResourceGroupID is that of the session. UserID is nil when the user of the session is gone,
// DeploymentID when the session serves no deployment.
type Kernel struct {
	Agent
	DomainID     entity.DomainID
	ProjectID    entity.ProjectID
	UserID       *entity.UserID
	DeploymentID *entity.DeploymentID
	SessionID    entity.SessionID
	KernelID     entity.FieldID[entity.KernelKind]
}

// ListAgentsOperation is the read of the agent targets by a metric collector.
func ListAgentsOperation() rbac.Operation {
	return operation(entity.AgentKind{}.Type(), "list_agent_metric_targets")
}

// ListKernelsOperation is the read of the kernel targets by a metric collector.
func ListKernelsOperation() rbac.Operation {
	return operation(entity.SessionKind{}.Type(), "list_session_metric_targets")
}

func operation(t entity.Type, action string) rbac.Operation {
	return rbac.Operation{EntityType: t, Permission: rbac.PermissionRead, ActionName: action, CodeOperation: errcode.Search}
}
