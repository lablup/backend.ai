package storagevolume

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// UsageTarget is a storage volume whose usage the Manager worker computes: the row the usage is
// stored on and the operation id of the computation that has not ended, empty when there is none.
type UsageTarget struct {
	ID          entity.StorageVolumeID
	Name        string
	OperationID string
}

// ScopeUsages is the usage of the quota scopes of a volume as computed at ComputedAt: the bytes of
// each quota scope id (`user:<id>` or `project:<id>`).
type ScopeUsages struct {
	ComputedAt time.Time
	Bytes      map[string]int64
}

// UsageRead is what reading the usage of a volume gave: the usages, or why there are none that
// can be used (no file, a bad signature or a file over the limit).
type UsageRead struct {
	Usages ScopeUsages
	// Invalid is empty when Usages can be stored.
	Invalid string
}
