package deployment

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// ReplicaGroupKind is the kind of a replica group, a field of a deployment. It has no node of
// its own in the permission graph; the kind types the id the worker and the history use.
type ReplicaGroupKind struct{}

// Type returns "replica_group".
func (ReplicaGroupKind) Type() entity.Type { return "replica_group" }

// ReplicaGroupID identifies a replica group.
type ReplicaGroupID = entity.ID[ReplicaGroupKind]

// ReplicaKind is the kind of a replica, a field of a deployment that serves through one session.
type ReplicaKind struct{}

// Type returns "replica".
func (ReplicaKind) Type() entity.Type { return "replica" }

// ReplicaID identifies a replica.
type ReplicaID = entity.ID[ReplicaKind]

// GroupState is the state of a replica group.
type GroupState string

// The states of a replica group.
const (
	GroupDeploying   GroupState = "deploying"
	GroupReady       GroupState = "ready"
	GroupTerminating GroupState = "terminating"
	GroupTerminated  GroupState = "terminated"
)

// ReplicaState is the state of a replica.
type ReplicaState string

// The states of a replica.
const (
	ReplicaCreating    ReplicaState = "creating"
	ReplicaRunning     ReplicaState = "running"
	ReplicaTerminating ReplicaState = "terminating"
	ReplicaTerminated  ReplicaState = "terminated"
)

// Traffic is the traffic target of a replica.
type Traffic string

// The traffic values.
const (
	TrafficActive   Traffic = "active"
	TrafficInactive Traffic = "inactive"
)

// MaxTrafficWeight is the weight of a replica group that takes all the traffic.
const MaxTrafficWeight int32 = 100

// HealthCheckObjectKind is the external_kind of the runtime object of a replica's health check;
// its name (external_id) is the replica id. The worker registers it when the session of the
// replica is made, and its observed_state is the health state of the replica.
const HealthCheckObjectKind = "health_check"

// Error codes of the transitions the worker records with a failure result.
const (
	// CodeDeployingTimeout is the code of a deployment that rolls back because the target
	// revision was not ready within deploying_timeout_seconds.
	CodeDeployingTimeout = "deploying_timeout"
	// CodeMetricUnavailable is the code of a deployment whose auto scaling rule could not read
	// its metric: the replica count stays.
	CodeMetricUnavailable = "metric_unavailable"
	// CodeReplicaRejected is the code of a replica whose session the creation function
	// refused.
	CodeReplicaRejected = "session_rejected"
	// CodeReplicaStartFailed is the code of a replica whose session ended before it ran.
	CodeReplicaStartFailed = "session_start_failed"
	// CodeReplicaSessionEnded is the code of a running replica whose session ended or is
	// ending.
	CodeReplicaSessionEnded = "session_ended"
)

// Slot is a requested quantity of a resource slot of a replica session.
type Slot struct {
	TypeID entity.ResourceSlotTypeID
	// Quantity is a decimal number.
	Quantity string
}

// Mount is a virtual folder a replica session mounts. A nil Destination, Subpath or
// VFolderID is a value the revision did not set.
type Mount struct {
	VFolderID   *entity.VFolderID
	Destination *string
	Subpath     *string
	Permission  string
}

// ReplicaSession is what the session creation function takes to make the session of a
// replica: the owner and the place of the deployment and the execution values of the revision.
type ReplicaSession struct {
	ReplicaID            ReplicaID
	SessionGroupID       entity.SessionGroupID
	DomainID             entity.DomainID
	ProjectID            entity.ProjectID
	OwnerID              entity.UserID
	ResourceGroupID      entity.ResourceGroupID
	RevisionID           uuid.UUID
	ImageID              *entity.ImageID
	Resources            []Slot
	CudaDevices          int32
	ClusterMode          string
	ClusterSize          int32
	Mounts               []Mount
	Environ              []byte
	ResourceOpts         []byte
	StartupCommand       *string
	BootstrapScript      *string
	CallbackURL          *string
	AgentIDs             []entity.AgentID
	AgentSelectionPolicy AgentSelectionPolicy
	DeviceModelID        *devicemodelentity.DeviceModelID
}

// RouteReplica is a replica of a route and the port of it that takes the traffic. Port is nil
// while the port of the model revision of the replica is not known.
type RouteReplica struct {
	ReplicaID ReplicaID
	Port      *Port
}

// RouteGroup is one replica group of a route: its traffic weight and the replicas that take
// the traffic.
type RouteGroup struct {
	ReplicaGroupID ReplicaGroupID
	Weight         int32
	Replicas       []RouteReplica
}

// Route is the access path of a deployment: the weight of each replica group and the replicas
// that take its traffic.
type Route struct {
	DeploymentID entity.DeploymentID
	OpenToPublic bool
	Groups       []RouteGroup
}

// The phases of the transitions and the Actions of the three Machines. A phase is the key of
// the failure rows of a state.
const (
	PhaseBeginDeploying    = "begin_deploying"
	PhaseFinishDeploying   = "finish_deploying"
	PhaseBeginRollingBack  = "begin_rolling_back"
	PhaseFinishRollingBack = "finish_rolling_back"
	PhaseBeginTerminating  = "begin_terminating"
	PhaseFinishTerminating = "finish_terminating"
	PhaseForce             = "force"
	PhaseBeginRunning      = "begin_running"
	PhaseFailCreating      = "fail_creating"

	PhasePrepareTarget    = "prepare_target"
	PhaseShiftTraffic     = "shift_traffic"
	PhaseRollbackTraffic  = "rollback_traffic"
	PhaseAutoScale        = "auto_scale"
	PhasePutRoute         = "put_route"
	PhaseDeleteRoute      = "delete_route"
	PhaseStep             = "step"
	PhaseAlign            = "align"
	PhaseScale            = "scale"
	PhaseTerminateSession = "terminate_session"
	PhaseObserveHealth    = "observe_health"
)

// SessionResult is what the session creation function returns for one replica: the id of the
// session it made, or the reason it refused.
type SessionResult struct {
	SessionID entity.SessionID
	// Rejected is a reason the rules of the session creation refused the request with, in
	// Code and Message. It is empty when the session was made.
	Rejected string
	Code     string
	// Wakes are the entity types besides the session whose Machines have work after the commit
	// of the creation: the network the session owns and the user directories it made.
	Wakes []entity.Type
}
