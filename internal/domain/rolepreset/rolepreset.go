package rolepreset

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RolePreset is a role preset as the layers exchange it.
type RolePreset struct {
	ID                entity.RolePresetID
	Name              string
	RoleNameTemplate  *string
	ScopeType         entity.Type
	ScopeID           *uuid.UUID
	AutoAssign        bool
	AutoAssignToOwner bool
	State             lifecycle.State
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Type is the entity type of a role preset.
func Type() entity.Type { return entity.RolePresetKind{}.Type() }

// PermissionPreset is one row of `role_permission_presets`.
type PermissionPreset struct {
	ID           uuid.UUID
	RolePresetID entity.RolePresetID
	EntityType   string
	Bit          rbac.Permission
	CreatedAt    time.Time
}

// Failure is one permission preset a partial bulk add or remove did not process.
type Failure struct {
	EntityType string
	Bit        rbac.Permission
	ID         uuid.UUID
	Err        error
}

// PermissionItem is the pair of an entity type and an operation a request names.
type PermissionItem struct {
	EntityType string
	Bit        rbac.Permission
}

// AddResult is the answer of an add: the permission presets it created and the ones it did not.
type AddResult struct {
	Successes []PermissionPreset
	Failed    []Failure
}

// RemoveResult is the answer of a partial bulk remove: each permission preset as it was before.
type RemoveResult = query.Partial[uuid.UUID, PermissionPreset]

// SeedResult is the answer of a seed of one preset: the preset after it, and whether the seed
// made it or changed it. A preset that already equals the seed is neither.
type SeedResult struct {
	Preset  RolePreset
	Created bool
	Changed bool
}
