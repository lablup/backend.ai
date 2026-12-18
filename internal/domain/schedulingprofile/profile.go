package schedulingprofile

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// AgentSelectionPolicy is the policy of a session or a deployment that names an agent, as the
// database stores it.
type AgentSelectionPolicy string

// The policies.
const (
	PolicyStrict    AgentSelectionPolicy = "strict"
	PolicyPreferred AgentSelectionPolicy = "preferred"
)

// PreemptionOrder is the order in which a session is chosen to be preempted.
type PreemptionOrder string

// The orders, as the database stores them.
const (
	OrderOldest            PreemptionOrder = "oldest"
	OrderNewest            PreemptionOrder = "newest"
	OrderFewestSessions    PreemptionOrder = "fewest-sessions"
	OrderSmallestResources PreemptionOrder = "smallest-resources"
)

// PreemptionMode is what happens to a preempted session.
type PreemptionMode string

// The modes.
const (
	ModeTerminate  PreemptionMode = "terminate"
	ModeReschedule PreemptionMode = "reschedule"
)

// VictimScope is the range of sessions a session may preempt.
type VictimScope string

// The scopes, as the database stores them.
const (
	ScopeUser          VictimScope = "user"
	ScopeProject       VictimScope = "project"
	ScopeDomain        VictimScope = "domain"
	ScopeResourceGroup VictimScope = "resource-group"
)

// RouteHealthStatus is the health status of a route.
type RouteHealthStatus string

// The statuses.
const (
	RouteNotChecked RouteHealthStatus = "not_checked"
	RouteHealthy    RouteHealthStatus = "healthy"
	RouteUnhealthy  RouteHealthStatus = "unhealthy"
	RouteDegraded   RouteHealthStatus = "degraded"
)

// Preemption is the preemption settings of a profile.
type Preemption struct {
	Enabled           bool
	Order             PreemptionOrder
	Mode              PreemptionMode
	MinRuntimeSeconds float64
	VictimScope       VictimScope
}

// Weight is the weight of one resource slot in the fair share calculation. Weight is a
// decimal in the text form of PostgreSQL numeric.
type Weight struct {
	SlotName string
	Weight   string
}

// FairShare is the fair share settings of a profile. DefaultWeight is a decimal in the text
// form of PostgreSQL numeric.
type FairShare struct {
	HalfLifeDays  int
	LookbackDays  int
	DefaultWeight string
	// Weights are the weights of the slots, in the order of their slot names.
	Weights []Weight
}

// Deployment is the deployment settings of a profile.
type Deployment struct {
	DefaultAgentSelectionPolicy    AgentSelectionPolicy
	DefaultDeployingTimeoutSeconds int
	RouteCleanupTargetStatuses     []RouteHealthStatus
}

// Profile is a scheduling profile as the layers exchange it.
type Profile struct {
	ID                                   entity.SchedulingProfileID
	Name                                 string
	Scheduler                            string
	SchedulerSettings                    entityext.Settings
	AgentSelector                        string
	AgentSelectorSettings                entityext.Settings
	PendingTimeoutSeconds                float64
	AllowFractionalResourceFragmentation bool
	DefaultTier                          int
	DefaultPriority                      int
	DefaultIsPreemptible                 bool
	DefaultAgentSelectionPolicy          AgentSelectionPolicy
	// CudaShareUnitMemory is the memory in bytes that one cuda.shares of a request stands for.
	CudaShareUnitMemory int64
	HandlerOptions      entityext.Settings
	Preemption          Preemption
	FairShare           FairShare
	Deployment          Deployment
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Type is the entity type of a scheduling profile.
func Type() entity.Type { return entity.SchedulingProfileKind{}.Type() }
