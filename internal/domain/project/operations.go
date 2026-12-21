package project

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a project the gate decides and the audit record names.

// GetOperation is the get of one project.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_project", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_projects", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_projects", errcode.Search)}
}

// UpdateOperation is the update of one project.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_project", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one project.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_project", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one project. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_project", errcode.Restore)}
}

// PurgeOperation is the purge request of one project.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_project", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_projects", errcode.Update)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_projects", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_projects", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_projects", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// JoinOperation is the join of users to a project: CREATE of the user type in the project.
func JoinOperation() rbac.MembershipOp {
	return rbac.MembershipOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionCreate, ActionName: "join_project_users", CodeOperation: errcode.Update,
	}}
}

// LeaveOperation is the leave of users from a project: SOFT_DELETE of the user type in the project.
func LeaveOperation() rbac.MembershipOp {
	return rbac.MembershipOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionSoftDelete, ActionName: "leave_project_users", CodeOperation: errcode.Update,
	}}
}

// CreateOperation is the create of a project in a domain: CREATE of the project type in the domain.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_project", errcode.Create)}
}

// ScopedSearchOperation is the search of the projects of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_projects", errcode.Search)}
}

// CursorSearchOperation is the global cursor search.
func CursorSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "cursor_search_projects", errcode.Search)}
}

// AggregateOperation is the global aggregate.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_projects", errcode.Search)}
}

// UsableResourceGroupsOperation is the search of the resource groups a project may use: the
// READ of the project.
func UsableResourceGroupsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_project_usable_resource_groups", errcode.Search)}
}

// SearchDeploymentsOperation is the search of the deployments of a project: READ of the
// deployment type in the project.
func SearchDeploymentsOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: entity.DeploymentKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_project_deployments", CodeOperation: errcode.Search,
	}}
}

// SearchImagesOperation is the search of the images a project may use: the READ of the project. The
// images themselves are read through the image Ops, which apply the filter of the image search
// and no permission on the namespaces.
func SearchImagesOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_project_images", errcode.Search)}
}
