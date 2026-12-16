package session

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// KernelObjectKind is the external_kind of the runtime object of a kernel; its name
// (external_id) is the id of the kernel.
const KernelObjectKind = "kernel"

// ObservedState is the state of a kernel the runtime reports, which `runtime_objects` holds as
// observed_state.
type ObservedState string

// The observed states of a kernel. Absent is not stored: the runtime does not know the
// kernel.
const (
	ObservedPrepared   ObservedState = "prepared"
	ObservedRunning    ObservedState = "running"
	ObservedTerminated ObservedState = "terminated"
	ObservedFailed     ObservedState = "failed"
	ObservedAbsent     ObservedState = "absent"
)

// KernelObserved is the JSON of the `observed` column of the runtime object of a kernel.
type KernelObserved struct {
	AgentID   string `json:"agent_id,omitempty"`
	ExitCode  *int32 `json:"exit_code,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	Message   string `json:"message,omitempty"`
}

// Reply is the answer of the runtime to a request it accepted for handling. Rejected means
// the runtime will not do the request, whatever the number of attempts (an error to give up
// on); an error to retry is the error the call returns.
type Reply struct {
	Rejected bool
	Code     string
	Message  string
}

// ImageRequest asks an agent to prepare the image of a kernel.
type ImageRequest struct {
	Name         string
	Kernel       entity.KernelID
	SessionID    entity.SessionID
	AgentID      entity.AgentID
	Image        string
	Architecture string
}

// KernelMount is a vfolder mount of a kernel.
type KernelMount struct {
	VFolderID   entity.VFolderID
	Subpath     string
	Destination string
	Permission  string
}

// KernelRequest asks an agent to create a kernel. Name is the id of the kernel, so a
// repeated request names the same kernel.
type KernelRequest struct {
	Name             string
	Kernel           entity.KernelID
	SessionID        entity.SessionID
	SessionName      string
	AgentID          entity.AgentID
	Image            string
	Architecture     string
	Resources        []Slot
	Shmem            *int64
	Environ          map[string]string
	Mounts           []KernelMount
	PreopenPorts     []int32
	UID              *int32
	MainGID          *int32
	SupplementaryGID []int32
	ClusterMode      ClusterMode
	ClusterSize      int32
	ClusterRole      string
	ClusterIdx       int32
	LocalRank        int32
	ClusterHostname  string
	NetworkType      *NetworkType
	NetworkID        *entity.NetworkID
	UseSudo          bool
	BootstrapScript  *string
	StartupCommand   *string
}

// KernelReport is what the runtime knows of a kernel.
type KernelReport struct {
	Name     string
	State    ObservedState
	AgentID  *entity.AgentID
	ExitCode *int32
	At       time.Time
}

// KernelRef names a kernel and the session it belongs to.
type KernelRef struct {
	Kernel    entity.KernelID
	SessionID entity.SessionID
}

// Answer is what the runtime answered to the request of one kernel: nothing when it took the
// request, Reply.Rejected when it gave up on it, Err when the call failed and is retried.
type Answer struct {
	KernelRef
	Reply Reply
	Err   string
}

// ActionOutcome is what recording the answers of the runtime did: the sessions whose request
// failed and is retried, and the sessions whose observation changed because the runtime gave up
// on a kernel.
type ActionOutcome struct {
	Retry   []entity.SessionID
	Applied []entity.SessionID
}
