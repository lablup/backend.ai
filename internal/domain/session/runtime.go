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

// The observed states of a kernel. Absent means the runtime does not know the kernel. In running
// and terminating, the observe Action stores it as terminated. In preparing and creating, it
// stores absent only when the report carries a wait reason, and drops it otherwise.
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
	// WaitReason is why the kernel waits in preparation or in start (`ImagePullBackOff`, an
	// unbound volume). Which wait it is follows from the state of the session.
	WaitReason string `json:"wait_reason,omitempty"`
}

// Reply is the answer of the runtime to a request it accepted for handling. Rejected means
// the runtime will not do the request, whatever the number of attempts (an error to give up
// on); an error to retry is the error the call returns.
type Reply struct {
	Rejected bool
	Code     string
	Message  string
}

// KernelMount is a vfolder mount of a kernel. VolumeID and VolumePath name where the vfolder is:
// the storage volume and the path relative to its root. VolumeID is nil for a vfolder that is
// on no managed volume, and VolumePath is empty while the Storage Proxy has not reported the
// relative path of the vfolder.
type KernelMount struct {
	VFolderID   entity.VFolderID
	VolumeID    *entity.StorageVolumeID
	VolumePath  string
	Subpath     string
	Destination string
	Permission  string
	Kind        MountKind
}

// MountKind is what a mount takes of its vfolder.
type MountKind string

const (
	// MountVFolder is the root of the vfolder. An empty kind is the same.
	MountVFolder MountKind = "vfolder"
	// MountUserDirectory is the directory of the owner of the session in the vfolder
	// (storageproxy.UserDirectoryPath of VolumePath and KernelRequest.OwnerID).
	MountUserDirectory MountKind = "user-directory"
)

// DefaultKernelUID is the uid of a kernel whose request names none: the default of the kernel
// entrypoint.
const DefaultKernelUID uint32 = 1000

// KernelUID returns the uid of the owner of the files of a kernel, from the uid of its request:
// DefaultKernelUID for none and for 0, as the kernel entrypoint runs such a kernel.
func KernelUID(uid *int32) uint32 {
	if uid == nil || *uid <= 0 {
		return DefaultKernelUID
	}
	return uint32(*uid)
}

// KernelDevice is the GPU the placement settled for a kernel: the memory in bytes of one device
// and its device model.
type KernelDevice struct {
	Memory int64
	// Model is nil for a device with no model name.
	Model *KernelDeviceModel
}

// KernelDeviceModel holds the names drivers report for a device model.
type KernelDeviceModel struct {
	Names []DeviceModelName
}

// DeviceModelName is the model name a driver reports for its devices.
type DeviceModelName struct {
	Driver string
	Name   string
}

// KernelRequest is the spec of a kernel the runtime prepares (`PrepareKernel`) and creates
// (`CreateKernel`). Name is the id of the kernel, so a repeated request names the same kernel.
// RegistryID is the container registry of the image, whose credential the runtime pulls with.
// DataGID is the group of the files of the vfolders, nil until the runtime config provides it.
// EnvironmentID is the execution environment of the agent the kernel is placed on, nil for an
// agent no environment reported: the worker sends the request to the runtime of that environment.
type KernelRequest struct {
	Name          string
	Kernel        entity.KernelID
	SessionID     entity.SessionID
	SessionName   string
	SessionType   Kind
	AgentID       entity.AgentID
	EnvironmentID *entity.ExecutionEnvironmentID
	Image         string
	Architecture  string
	RegistryID    *entity.ContainerRegistryID
	Resources     []Slot
	// CudaDevices is the number of whole devices the kernel asks for; 0 asks for the memory of
	// cuda.mem. Resources then holds the settled cuda.mem (devices x device memory) and the
	// runtime claims whole devices with CudaDeviceMemory.
	CudaDevices int32
	// CudaDeviceMemory is the memory in bytes of the smallest device of the agent, which the claim
	// of whole devices requests of each device. 0 when the agent has none.
	CudaDeviceMemory int64
	// Device is the GPU the claim of the kernel is limited to, nil when none is settled. Its
	// memory takes the place of CudaDeviceMemory.
	Device       *KernelDevice
	Shmem        *int64
	Environ      map[string]string
	Mounts       []KernelMount
	PreopenPorts []int32
	// RevisionPorts are the ports of the model revision of a replica, in their order, set for its
	// main kernel. The runtime declares them on the kernel, the first one under a name a route
	// refers to. They are apart from PreopenPorts.
	RevisionPorts    []int32
	UID              *int32
	MainGID          *int32
	DataGID          *int32
	SupplementaryGID []int32
	ClusterMode      ClusterMode
	ClusterSize      int32
	ClusterRole      string
	ClusterIdx       int32
	LocalRank        int32
	ClusterHostname  string
	NetworkType      *NetworkType
	NetworkID        *entity.NetworkID
	// ProjectID is the project of the session. A runtime that isolates the kernels of a network
	// reads it to let the kernels of a project reach each other.
	ProjectID entity.ProjectID
	// DomainID, OwnerID and ResourceGroupID are the domain, the owner and the resource group of the
	// session. OwnerID is nil when the owner user is deleted. DeploymentID is the deployment of a
	// replica session, nil for a session that is not a replica.
	DomainID        entity.DomainID
	OwnerID         *entity.UserID
	ResourceGroupID entity.ResourceGroupID
	// NodeLabelKey is the node label key of the cluster of the agent, empty for a cluster without
	// one. NodeLabelValues are the values of it the resource group selects there, in their order.
	// A runtime does not place a kernel with a key and no value. ExcludedNodes are the nodes of
	// those values whose agent is of another resource group; a runtime does not place the kernel
	// on them.
	NodeLabelKey    string
	NodeLabelValues []string
	ExcludedNodes   []string
	DeploymentID    *entity.DeploymentID
	UseSudo         bool
	BootstrapScript *string
	StartupCommand  *string
	// RunsImageCommand is true for a kernel that runs the command of its image. ImageCommand is
	// that command as it was saved when the session was created (ImageCommand). Its values may
	// hold secrets: do not log them or put them in an error.
	RunsImageCommand bool
	ImageCommand     []string
	// Apps are the apps of the session, set for its main kernel. RuntimePath is the value of the
	// label `ai.backend.runtime-path` of the image, empty for none.
	Apps        []App
	RuntimePath string
	// HealthCheck is the health check of the revision of a replica session, set for its main
	// kernel. nil for a kernel with no application to check.
	HealthCheck *HealthCheck
}

// ImageCommand returns the command of an image: its ENTRYPOINT followed by its CMD. It is nil
// when either is not saved, and empty for an image that has neither.
func ImageCommand(entrypoint, cmd []string) []string {
	if entrypoint == nil || cmd == nil {
		return nil
	}
	return append(append([]string{}, entrypoint...), cmd...)
}

// HealthCheck is the HTTP check of the application a kernel serves. The times are seconds.
type HealthCheck struct {
	Port       int32
	Path       string
	Interval   float64
	MaxRetries int32
	// InitialDelay is how long a new replica may take to pass its first check. It does not
	// delay that check.
	InitialDelay       float64
	MaxWaitTime        float64
	ExpectedStatusCode int32
}

// KernelHealth is whether the application of a kernel passes its health check.
type KernelHealth string

const (
	KernelHealthy   KernelHealth = "healthy"
	KernelUnhealthy KernelHealth = "unhealthy"
)

// KernelHealthReport is what the runtime knows of the health of a kernel with a health check.
type KernelHealthReport struct {
	Name   string
	Health KernelHealth
	At     time.Time
}

// KernelReport is what the runtime knows of a kernel.
type KernelReport struct {
	Name     string
	State    ObservedState
	AgentID  *entity.AgentID
	ExitCode *int32
	// WaitReason is the reason the kernel waits in preparation or in start.
	WaitReason string
	At         time.Time
	// Allocation is what the runtime gave the kernel; nil when it does not know, which changes
	// no record.
	Allocation *KernelAllocation
}

// KernelAllocation is the devices the runtime gave a kernel.
type KernelAllocation struct {
	Devices []AllocatedDevice
}

// AllocatedDevice is a GPU a kernel got, named by its location.
type AllocatedDevice struct {
	Driver string
	Pool   string
	Name   string
	// SharedMemory is the bytes of a memory share; nil is the memory of the device.
	SharedMemory *int64
}

// KernelDeviceRecord is what tells whether the devices of a kernel are unknown.
type KernelDeviceRecord struct {
	// GPU is true for a kernel that asked for a GPU.
	GPU      bool
	State    KernelState
	Started  bool
	Exited   bool
	Recorded bool
}

// Unknown reports whether the kernel ran and ended before its devices were recorded. An exit
// code counts as a run: a short kernel can end before it is observed running.
func (r KernelDeviceRecord) Unknown() bool {
	return r.GPU && r.State == KernelTerminated && (r.Started || r.Exited) && !r.Recorded
}

// KernelRef names a kernel and the session it belongs to. EnvironmentID is the execution
// environment of the agent the kernel is placed on, nil for an agent no environment reported.
type KernelRef struct {
	Kernel        entity.KernelID
	SessionID     entity.SessionID
	EnvironmentID *entity.ExecutionEnvironmentID
}

// KernelTarget names a kernel in a runtime and the execution environment whose runtime holds
// it. The runtime of the worker routes every call that is not a request of the kernel (a
// terminate, an observe) by EnvironmentID; nil is the default runtime.
type KernelTarget struct {
	Name          string
	EnvironmentID *entity.ExecutionEnvironmentID
	// DeleteGroup is read by a release: true when the session of the kernel ends and the kernel is
	// of its current generation, so the release also deletes the PodGroup of the session. A kernel
	// of an earlier generation leaves it, because a new generation of the session may own it.
	DeleteGroup bool
	// NoAgent is true for a kernel that was never placed on an agent: the runtime holds nothing of
	// it, so a release needs no request.
	NoAgent bool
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
