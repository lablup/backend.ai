package container

import "github.com/lablup/backend.ai/internal/domain/entity"

// ContainerSpec is the content of one container. A session and a deployment both use it.
type ContainerSpec struct {
	Image Image
	Start Start
	Env   map[string]string
	// SecretEnv holds the secrets and the values that change apart from a revision. It applies
	// from the next container that starts.
	SecretEnv map[string]string
	User      ContainerUser
	Resources []Resource
	// Devices is the condition of the GPUs; nil is no GPU condition.
	Devices   *DeviceRequest
	SharedMem int64
	// Mounts holds only the mounts that passed the permission decision.
	Mounts []Mount
	Apps   []App
	// Ports are the ports the apps open. The first one is the default port.
	Ports  []int32
	Health *HealthCheck
	// Owner is the owner that metrics, logs and usage are attributed to.
	Owner Owner
}

// Image is the image of a container.
type Image struct {
	Name string
	// Registry is the credential the image is pulled with.
	Registry     *entity.ContainerRegistryID
	Architecture string
}

// Start is what a container runs when it starts.
type Start struct {
	// ImageCommand is nil for the default start of Backend.AI.
	ImageCommand []string
	Bootstrap    string
	Script       string
	RuntimePath  string
}

// ContainerUser is the user a container runs as.
type ContainerUser struct {
	UID, GID *int32
	Groups   []int32
	Sudo     bool
}

// DeviceRequest is the condition of a GPU request.
// A deployment is applied before its node is known, so the worker settles the memory and the
// model first.
type DeviceRequest struct {
	// Count is the number of whole devices; 0 is a request that shares memory.
	Count int32
	// MemoryBytes is the memory of one device.
	MemoryBytes int64
	// Model is nil for no model condition.
	Model *DeviceModel
}

// DeviceModel is the device model a request accepts.
type DeviceModel struct {
	Names []DeviceModelName
	// Unnamed is a device that reports no model name.
	Unnamed bool
}

// Owner is who a container belongs to.
type Owner struct {
	// User is nil for a deleted user.
	User          *entity.UserID
	Domain        entity.DomainID
	Project       entity.ProjectID
	ResourceGroup entity.ResourceGroupID
}
