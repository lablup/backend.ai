package deployment

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// State is the current state of a deployment.
type State string

// The states.
const (
	StatePending     State = "pending"
	StateDeploying   State = "deploying"
	StateRollingBack State = "rolling_back"
	StateReady       State = "ready"
	StateTerminating State = "terminating"
	StateTerminated  State = "terminated"
)

// DesiredState is the request the worker handles.
type DesiredState string

// The desired states.
const (
	DesiredReady      DesiredState = "ready"
	DesiredTerminated DesiredState = "terminated"
)

// AgentSelectionPolicy is how the agents linked to a deployment are used.
type AgentSelectionPolicy string

// The agent selection policies.
const (
	AgentSelectionStrict    AgentSelectionPolicy = "strict"
	AgentSelectionPreferred AgentSelectionPolicy = "preferred"
)

// Manager is the entity that owns a deployment and is the only one to change its revisions.
type Manager string

// ManagerModelDeployment is a model deployment.
const ManagerModelDeployment Manager = "model_deployment"

// Deployment is a deployment as the layers exchange it.
type Deployment struct {
	ID                  entity.DeploymentID
	Name                string
	DomainID            entity.DomainID
	ProjectID           entity.ProjectID
	ResourceGroupID     entity.ResourceGroupID
	CreatorID           *entity.UserID
	OwnerID             entity.UserID
	Tags                []string
	DesiredState        DesiredState
	State               State
	TargetRevisionID    *uuid.UUID
	CurrentRevisionID   *uuid.UUID
	PrimaryReplicaGroup *uuid.UUID
	TargetReplicaGroup  *uuid.UUID
	ReplicaCount        int32
	DesiredReplicaCount *int32
	OpenToPublic        bool
	// RoutePort is the port the route opens; nil is the first port of each revision.
	RoutePort            *int32
	URL                  *string
	Strategy             string
	StrategySettings     []byte
	RevisionHistoryLimit int32
	DeployingTimeoutSecs int32
	AgentSelectionPolicy AgentSelectionPolicy
	// ManagedBy is nil for a deployment nothing owns.
	ManagedBy    *Manager
	CreatedAt    time.Time
	UpdatedAt    time.Time
	TerminatedAt *time.Time
}

// Type is the entity type of a deployment.
func Type() entity.Type { return entity.DeploymentKind{}.Type() }
