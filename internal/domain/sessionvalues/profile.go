package sessionvalues

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// Profile is a session profile: the values a session takes when its request gives none, and
// the account the kernels run as. A nil field is a value the profile does not set.
type Profile struct {
	UID               *int32
	MainGID           *int32
	UseSudo           *bool
	ClusterMode       *ClusterMode
	Interpolation     *Interpolation
	ImageID           *entity.ImageID
	Shmem             *int64
	StartupCommand    *string
	BootstrapScript   *string
	BatchTimeoutSec   *int32
	Slots             []SlotInput
	SupplementaryGIDs []int32
	Environ           []EnvironInput
	Mounts            []MountInput
}

// SlotInput is a requested quantity of a resource slot.
type SlotInput = resourceopts.Slot

// ClusterMode is how the kernels of a session are placed.
type ClusterMode string

// The cluster modes.
const (
	SingleNode ClusterMode = "single-node"
	MultiNode  ClusterMode = "multi-node"
)

// Delimiter is a pair of delimiters of a variable in the service arguments.
type Delimiter struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Interpolation is the variable syntax of the service arguments.
type Interpolation struct {
	Delimiters []Delimiter `json:"delimiters"`
}

// EnvironInput is an environment variable of a kernel group.
type EnvironInput struct {
	Key   string
	Value string
}
