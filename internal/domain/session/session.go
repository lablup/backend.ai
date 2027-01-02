package session

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
)

// Type is the entity type of a session.
func Type() entity.Type { return entity.SessionKind{}.Type() }

// State is the state of a session, which the worker changes (the api writes pending only).
type State string

// The session states.
const (
	StatePending     State = "pending"
	StateReserved    State = "reserved"
	StatePreparing   State = "preparing"
	StateCreating    State = "creating"
	StateRunning     State = "running"
	StateStopping    State = "stopping"
	StateStopped     State = "stopped"
	StateTerminating State = "terminating"
	StateTerminated  State = "terminated"
	StateCancelled   State = "cancelled"
)

// Finished reports whether the session reached an end state.
func (s State) Finished() bool { return s == StateTerminated || s == StateCancelled }

// DesiredState is the request the worker handles.
type DesiredState string

// The desired states.
const (
	DesiredRunning    DesiredState = "running"
	DesiredStopped    DesiredState = "stopped"
	DesiredTerminated DesiredState = "terminated"
)

// Kind is the type of a session.
type Kind string

// The session types.
const (
	KindInteractive Kind = "interactive"
	KindBatch       Kind = "batch"
	KindInference   Kind = "inference"
	KindSystem      Kind = "system"
)

// ClusterMode is how the kernels of a session are placed.
type ClusterMode = sessionvalues.ClusterMode

// The cluster modes.
const (
	SingleNode = sessionvalues.SingleNode
	MultiNode  = sessionvalues.MultiNode
)

// AgentSelectionPolicy tells whether the designated agents are a hard condition.
type AgentSelectionPolicy string

// The agent selection policies.
const (
	AgentStrict    AgentSelectionPolicy = "strict"
	AgentPreferred AgentSelectionPolicy = "preferred"
)

// NetworkType is the network of a session.
type NetworkType string

// The network types.
const (
	NetworkVolatile   NetworkType = "volatile"
	NetworkPersistent NetworkType = "persistent"
	NetworkHost       NetworkType = "host"
)

// Result is how a session or a kernel ended.
type Result string

// The results.
const (
	ResultUndefined Result = "undefined"
	ResultSuccess   Result = "success"
	ResultFailure   Result = "failure"
)

// Delimiter is a pair of delimiters of a variable in the service arguments.
type Delimiter = sessionvalues.Delimiter

// Interpolation is the variable syntax of the service arguments.
type Interpolation = sessionvalues.Interpolation

// Batch is the batch setting of a batch session.
type Batch struct {
	RequestedStartsAt *time.Time
	TimeoutSec        *int32
}

// Session is a session as the layers exchange it. The kernel groups, the kernels and the
// allocations are read apart.
type Session struct {
	ID                   entity.SessionID
	Name                 string
	Kind                 Kind
	Tier                 int32
	Priority             int32
	IsPreemptible        bool
	ClusterMode          ClusterMode
	ClusterSize          int32
	Tag                  *string
	CallbackURL          *string
	UseSudo              bool
	AgentSelectionPolicy AgentSelectionPolicy
	Interpolation        *Interpolation
	Batch                *Batch
	NetworkType          *NetworkType
	NetworkID            *entity.NetworkID
	DesiredState         DesiredState
	State                State
	Result               Result
	StartedAt            *time.Time
	TerminatedAt         *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time

	ProjectID       entity.ProjectID
	UserID          *entity.UserID
	ResourceGroupID entity.ResourceGroupID
	SessionGroupID  *entity.SessionGroupID
	ReplicaID       *uuid.UUID
}

// Slot is a quantity of one resource slot, by the name of the slot type.
type Slot = container.Resource

// KernelGroup is the execution setting of one role of a session.
type KernelGroup struct {
	ID              entity.KernelGroupID
	SessionID       entity.SessionID
	Role            string
	ReplicaCount    int32
	ImageID         *entity.ImageID
	ImageName       *string
	Architecture    *string
	Shmem           *int64
	StartupCommand  *string
	BootstrapScript *string
	PreopenPorts    []int32
	// RunsImageCommand is true for a group that runs the command of its image when it has no
	// startup command.
	RunsImageCommand bool
	// CudaDevices is the number of whole devices each kernel of the group asks for. 0 is a
	// request of the memory of cuda.mem.
	CudaDevices int32
	// DeviceModelID is the device model the group asked for, nil when it named none. The model
	// a kernel got is not this one.
	DeviceModelID *devicemodelentity.DeviceModelID
	CreatedAt     time.Time
}

// Kernel is a kernel of a session.
type Kernel struct {
	ID              entity.KernelID
	SessionID       entity.SessionID
	KernelGroupID   entity.KernelGroupID
	ClusterRole     string
	ClusterIdx      int32
	LocalRank       int32
	ClusterHostname string
	AgentID         *entity.AgentID
	IsCurrent       bool
	State           string
	StateChangedAt  time.Time
	Result          Result
	ExitCode        *int32
	StartedAt       *time.Time
	TerminatedAt    *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// SlotTotal is the requested and used quantity of one slot, summed over kernels.
type SlotTotal struct {
	SlotName  string
	Requested string
	// Used is empty for a slot no kernel has started to use.
	Used string
}

// Detail is what a session response shows besides the row: the domain of its project, the id of
// its main kernel group, the requested and used slots of its current kernels, the sessions it
// depends on, the agents it names, the recipe it started from, the apps of its main kernel and
// why it waits.
type Detail struct {
	SessionID         entity.SessionID
	DomainID          entity.DomainID
	MainKernelGroupID entity.KernelGroupID
	Allocation        []SlotTotal
	Dependencies      []entity.SessionID
	DesignatedAgents  []entity.AgentID
	Recipe            recipeentity.Source
	// Apps is in the order of the port.
	Apps []App
	// WaitReason is nil for a session that is not pending and for one with no reason.
	WaitReason *WaitReason
}

// KernelGroupList is the kernel groups of one session, the main group first.
type KernelGroupList struct {
	SessionID entity.SessionID
	Groups    []KernelGroup
}

// KernelList is the kernels of one session, in the order of the local rank.
type KernelList struct {
	SessionID entity.SessionID
	Kernels   []Kernel
}
