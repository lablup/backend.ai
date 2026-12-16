package permission

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a permission the gate decides: the permission is a field of its role, so
// the entity type of an operation is the role.

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.RoleKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// ReadOperation is the read of the permissions of a role.
func ReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "read_role_permissions", errcode.Read)}
}

// SearchOperation is the global search of the permissions.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_permissions", errcode.Search)}
}

// AddOperation is the add of permissions to a role: UPDATE of the role.
func AddOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "add_role_permissions", errcode.Create)}
}

// RemoveOperation is the removal of permissions of a role: UPDATE of the role.
func RemoveOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "remove_role_permissions", errcode.Update)}
}

// ReplaceOperation is the replace of the permissions of a role: UPDATE of the role.
func ReplaceOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "replace_role_permissions", errcode.Update)}
}

// BulkAddOperation is the partial bulk add.
func BulkAddOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_add_role_permissions", errcode.Create)}
}

// BulkRemoveOperation is the partial bulk remove.
func BulkRemoveOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_remove_role_permissions", errcode.Update)}
}

// HeldOperation is the read of the permissions the acting user holds, within the scope of the
// acting user itself.
func HeldOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "read_my_held_permissions", errcode.Read)}
}
