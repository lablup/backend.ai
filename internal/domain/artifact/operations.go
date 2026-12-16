package artifact

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an artifact the gate decides and the audit record names.

// GetOperation is the get of one artifact.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_artifact", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_artifacts", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_artifacts", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_artifacts", errcode.Search)}
}

// ListOperation is the list of the artifacts under several registries. The permission is
// asked of each registry and of each artifact.
func ListOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType:    entity.ArtifactRegistryKind{}.Type(),
		Permission:    rbac.PermissionRead,
		ActionName:    "list_registry_artifacts",
		CodeOperation: errcode.Search,
	}}
}

// UpdateOperation is the update of one artifact.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_artifact", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_artifacts", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one artifact.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_artifact", errcode.SoftDelete)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_artifacts", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one artifact. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_artifact", errcode.Restore)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_artifacts", errcode.Restore)}
}

// PurgeOperation is the purge of one artifact.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_artifact", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_artifacts", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
