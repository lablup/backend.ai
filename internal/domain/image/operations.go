package image

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an image the gate decides and the audit record names.

// GetOperation is the get of one image.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_image", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_images", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_images", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search is.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_images", errcode.Search)}
}

// ScopedSearchOperation is the search of the images within namespaces: the bit for the image
// type in each namespace.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_images", errcode.Search)}
}

// PublicSearchOperation is the search of the images of the public namespaces: the bit for
// the image type in the public scope, which every user holds.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_images", errcode.Search)}
}

// ProjectSearchOperation is the search of the images a project may use: the READ of the
// project, the decision of the project and not of its namespaces.
func ProjectSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_project_images", CodeOperation: errcode.Search,
	}}
}

// NamespaceListOperation is the list of the images under each of several namespaces: the
// bit for the image type in each namespace, each decided on its own.
func NamespaceListOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_namespace_images", errcode.Search)}
}

// ListSessionsOperation is the list of the sessions that run an image: the READ of the image.
func ListSessionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_image_sessions", errcode.Search)}
}

// ListAliasesOperation is the list of the aliases under several images. The permission is
// asked of each image.
func ListAliasesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_image_aliases", errcode.Search)}
}

// UpdateOperation is the update of one image.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_image", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one image.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_image", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one image. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_image", errcode.Restore)}
}

// PurgeOperation is the purge request of one image.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_image", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_images", errcode.Update)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_images", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_images", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_images", errcode.Purge)}
}

// AddAliasOperation is the alias add. It is decided on the image entity type as a whole, so
// a superadmin passes it.
func AddAliasOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionUpdate, "add_image_alias", errcode.Create)}
}

// RemoveAliasOperation is the alias removal, decided as the alias add is.
func RemoveAliasOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionUpdate, "remove_image_alias", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: EntityType(), Permission: p, ActionName: action, CodeOperation: code}
}
