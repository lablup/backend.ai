package globalsettings

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// EntityType names the global values in operations and error codes. It is not a permission
// type (BEP-1102): it has no node in the permission graph and no role holds a bit on it.
const EntityType entity.Type = "global_settings"

// Settings are the global values.
type Settings struct {
	// MaxAccessTokenLifetimeDays is the maximum lifetime of an access token in days.
	MaxAccessTokenLifetimeDays int
	// UpdatedAt is when a value was last changed.
	UpdatedAt time.Time
}

// ReadOperation is the read of the global values, open to every signed-in user.
func ReadOperation() rbac.Operation {
	return rbac.Operation{EntityType: EntityType, Permission: rbac.PermissionRead, ActionName: "get_global_settings", CodeOperation: errcode.Read}
}
