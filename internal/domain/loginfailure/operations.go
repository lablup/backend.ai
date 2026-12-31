package loginfailure

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ReadOwnBlockOperation is the check of the login block of a signed-in user: a READ of the user,
// for the user itself and a superadmin (rbac.Operation.SelfOnly).
func ReadOwnBlockOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "get_user_login_block", CodeOperation: errcode.Read, SelfOnly: true,
	}}
}
