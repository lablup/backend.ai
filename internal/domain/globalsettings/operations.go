package globalsettings

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The bounds of the maximum lifetime of an access token in days. The CHECK of the column and
// the `validate` tags of the API hold the same values.
const (
	MinMaxAccessTokenLifetimeDays = 1
	MaxMaxAccessTokenLifetimeDays = 3650
)

// UpdateOperation is the update of the global values: a superadmin only.
func UpdateOperation() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: rbac.Operation{EntityType: EntityType, Permission: rbac.PermissionUpdate, ActionName: "update_global_settings", CodeOperation: errcode.Update}}
}

// UpdateInput is the input of an update. A value left out stays.
type UpdateInput struct {
	MaxAccessTokenLifetimeDays patch.Value[int]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.MaxAccessTokenLifetimeDays.IsOmitted() }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.MaxAccessTokenLifetimeDays.IsNull() {
		return invalidUpdate("the maximum lifetime of an access token cannot be null")
	}
	if n, ok := in.MaxAccessTokenLifetimeDays.Get(); ok && (n < MinMaxAccessTokenLifetimeDays || n > MaxMaxAccessTokenLifetimeDays) {
		return invalidUpdate(fmt.Sprintf("the maximum lifetime of an access token is from %d to %d days, not %d",
			MinMaxAccessTokenLifetimeDays, MaxMaxAccessTokenLifetimeDays, n))
	}
	return nil
}

// AuditDetail names the values of the input, for the description of the audit entry.
func (in UpdateInput) AuditDetail() string {
	if in.IsEmpty() {
		return "no value"
	}
	if n, ok := in.MaxAccessTokenLifetimeDays.Get(); ok {
		return fmt.Sprintf("max_access_token_lifetime_days=%d", n)
	}
	return "max_access_token_lifetime_days=null"
}

func invalidUpdate(msg string) error {
	return errcode.NewEntity(EntityType, errcode.Update, errcode.InvalidInput).WithMsg(msg)
}
