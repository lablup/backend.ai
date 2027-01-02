package deployment

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
)

// ReplicaGroupKind is the kind of a replica group.
type ReplicaGroupKind = replicagroup.ReplicaGroupKind

// ReplicaGroupID identifies a replica group.
type ReplicaGroupID = replicagroup.ReplicaGroupID

// ReplicaKind is the kind of a replica, a field of a deployment that serves through one session.
type ReplicaKind = replicagroup.ReplicaKind

// ReplicaID identifies a replica.
type ReplicaID = replicagroup.ReplicaID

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

// TrafficLabelObjectKind is the external_kind of the runtime object of the traffic label of a
// replica's Pod; its name (external_id) is the replica id. Its observed_state is the label the
// worker last wrote, writing or writing_not_receiving while a write of it is not confirmed, and
// there is none before the first write.
const TrafficLabelObjectKind = "traffic_label"

// The values of a traffic label.
const (
	TrafficLabelReceiving           = "receiving"
	TrafficLabelNotReceiving        = "not_receiving"
	TrafficLabelWriting             = "writing"
	TrafficLabelWritingNotReceiving = "writing_not_receiving"
)

// TrafficLabel is what the Pod of the main kernel of a replica is to be labelled with.
type TrafficLabel struct {
	ID      ReplicaID
	GroupID uuid.UUID
	// Receiving is whether the replica takes requests.
	Receiving bool
	// Kernel is the name of the main kernel. It is empty when no kernel is on an agent, so
	// there is no Pod to label.
	Kernel        string
	EnvironmentID *entity.ExecutionEnvironmentID
	// Timeout is the most the write may take.
	Timeout time.Duration
	// Marked is when the write was recorded as unconfirmed. Only a record that still finds that
	// mark is kept.
	Marked time.Time
}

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
	// CodeTrafficLabelFailed is the code of a replica whose traffic label could not be written.
	CodeTrafficLabelFailed = "traffic_label_failed"
	// CodeAddressUnreached is the code of a deployment whose cluster could not be asked to
	// write an address.
	CodeAddressUnreached = "address_unreached"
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
	// Content is what the complete revision holds besides the values above; the session takes no
	// value of a session profile.
	Content RevisionContent
	// Metrics is where the metrics of a replica of a replica group are read; nil for none. A
	// session reads it from the revision itself.
	Metrics *metricsendpoint.Endpoint
}

// RevisionContent is what a complete revision holds besides the values of ReplicaSession. The
// stored values of a component of a deployment group hold it as the mark of a complete content.
type RevisionContent struct {
	// UID and MainGID nil leave the account to the agent.
	UID               *int32  `json:"uid"`
	MainGID           *int32  `json:"mainGid"`
	SupplementaryGIDs []int32 `json:"supplementaryGids"`
	UseSudo           bool    `json:"useSudo"`
	// Interpolation nil is the default delimiters.
	Interpolation *sessionvalues.Interpolation `json:"interpolation"`
	// ImageCommand is the ENTRYPOINT followed by the CMD of the image. Nil is not known: it is
	// read from the image; empty is an image with neither.
	ImageCommand []string `json:"imageCommand"`
	// ServicePorts is the value of the label `ai.backend.service-ports` of the image.
	ServicePorts string `json:"servicePorts"`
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
	PhaseStep             = "step"
	PhaseAlign            = "align"
	PhaseScale            = "scale"
	PhaseTerminateSession = "terminate_session"
	PhaseObserveHealth    = "observe_health"
	PhaseLabelTraffic     = "label_traffic"
	// PhaseWriteAddress is the phase of the deployment Action that writes its addresses.
	PhaseWriteAddress = "write_address"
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
