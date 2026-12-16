package vfolder

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a vfolder the gate decides and the audit record names.

// CreateOperation is the create of a vfolder in a project: CREATE of the vfolder type in the
// project.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_vfolder", errcode.Create)}
}

// CloneOperation is the clone of a vfolder into the personal project of the user: CREATE of
// the vfolder type in that project.
func CloneOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "clone_vfolder", errcode.Create)}
}

// CloneSourceOperation is the read of the source of a clone.
func CloneSourceOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "clone_vfolder", errcode.Create)}
}

// GetOperation is the get of one vfolder.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_vfolder", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_vfolders", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_vfolders", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search is.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_vfolders", errcode.Search)}
}

// ScopedSearchOperation is the search of the vfolders of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_vfolders", errcode.Search)}
}

// UpdateOperation is the update of one vfolder, and the write of a mount policy.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_vfolder", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one vfolder.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_vfolder", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one vfolder. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_vfolder", errcode.Restore)}
}

// PurgeOperation is the purge request of one vfolder.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_vfolder", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_vfolders", errcode.Update)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_vfolders", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_vfolders", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_vfolders", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// ListSessionsOperation is the list of the sessions that mount a vfolder: the READ of the vfolder.
func ListSessionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_vfolder_sessions", errcode.Search)}
}

// IssueFileTokenReadOperation is the issue of a file token that reads files: the READ of the vfolder.
func IssueFileTokenReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "issue_vfolder_file_token", errcode.Create)}
}

// IssueFileTokenWriteOperation is the issue of a file token that changes files: the UPDATE of
// the vfolder.
func IssueFileTokenWriteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "issue_vfolder_file_token", errcode.Create)}
}
