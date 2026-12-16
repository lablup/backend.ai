package sessionprofile

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// ClusterMode is how the kernels of a session are placed, as the database stores it.
type ClusterMode string

// The cluster modes.
const (
	SingleNode ClusterMode = "single-node"
	MultiNode  ClusterMode = "multi-node"
)

// MountPermission is how a vfolder is mounted, as the database stores it.
type MountPermission string

// The mount permissions.
const (
	MountNone      MountPermission = "none"
	MountReadOnly  MountPermission = "ro"
	MountReadWrite MountPermission = "rw"
)

// Delimiter is a pair of delimiters that marks a variable in the service arguments.
type Delimiter struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Slot is an amount of one resource slot. Quantity is a decimal in the text form of
// PostgreSQL numeric.
type Slot struct {
	SlotName string
	Quantity string
}

// Mount is a mount a profile adds to a kernel.
type Mount struct {
	VFolderID        uuid.UUID
	MountDestination *string
	Subpath          *string
	MountPermission  *MountPermission
}

// Kernel is the default values of a kernel in a profile.
type Kernel struct {
	ImageID             *uuid.UUID
	SharedMemory        *int64
	Resources           []Slot
	Environ             []byte
	StartupCommand      *string
	BootstrapScript     *string
	BatchTimeoutSeconds *int
	Mounts              []Mount
}

// Profile is a session profile as the layers exchange it. Environ is a JSON object.
type Profile struct {
	ID                entity.SessionProfileID
	Name              string
	ContainerUID      *int
	ContainerMainGID  *int
	SupplementaryGIDs []int
	UseSudo           *bool
	ClusterMode       *ClusterMode
	// InterpolationDelimiters is nil when none is set.
	InterpolationDelimiters []Delimiter
	Kernel                  Kernel
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// Type is the entity type of a session profile.
func Type() entity.Type { return entity.SessionProfileKind{}.Type() }
