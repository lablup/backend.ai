package role

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a role the gate decides and the audit record names.

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// CreateOperation is the create of a role in a scope: CREATE of the role type in the scope.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_role", errcode.Create)}
}

// GetOperation is the get of one role.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_role", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_roles", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_roles", errcode.Search)}
}

// CursorSearchOperation is the global cursor search.
func CursorSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "cursor_search_roles", errcode.Search)}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_roles", errcode.Search)}
}

// ScopedSearchOperation is the search of the roles of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_roles", errcode.Search)}
}

// UpdateOperation is the update of one role.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_role", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one role.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_role", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one role. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_role", errcode.Restore)}
}

// PurgeOperation is the purge of one role.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_role", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_roles", errcode.Update)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_roles", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_roles", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_roles", errcode.Purge)}
}

// LinkOperation is the grant of one role to one user. The permission is asked of both ends.
func LinkOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionCreate, "link_role_user", errcode.Create)}
}

// UnlinkOperation is the revoke of one role from one user, a purge of the relation row. The
// permission is asked of both ends, and it is the permission of a soft delete.
func UnlinkOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionSoftDelete, "unlink_role_user", errcode.Purge)}
}

// BulkGetUsersOperation is the read of the relations of several pairs, which the `node` of a
// relation asks. The permission is asked of both ends of each pair.
func BulkGetUsersOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_role_users", errcode.Read)}
}

// PartialBulkLinkOperation is the partial bulk grant.
func PartialBulkLinkOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionCreate, "partial_bulk_link_role_users", errcode.Create)}
}

// PartialBulkUnlinkOperation is the partial bulk revoke.
func PartialBulkUnlinkOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_unlink_role_users", errcode.Purge)}
}

// SearchUsersOperation is the global search of the relations.
func SearchUsersOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_role_users", errcode.Search)}
}

// ScopedSearchUsersOperation is the search of the relations of roles or users.
func ScopedSearchUsersOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_role_users", errcode.Search)}
}
