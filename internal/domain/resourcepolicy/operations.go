package resourcepolicy

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a resource policy the gate decides and the audit record names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_resource_policy", errcode.Create)}
}

// GetOperation is the get of one resource policy.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_resource_policy", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_resource_policies", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_resource_policies", errcode.Search)}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_resource_policies", errcode.Search)}
}

// ScopedSearchOperation is the search of the resource policies of the users, projects and
// domains of the scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_resource_policies", errcode.Search)}
}

// UpdateOperation is the update of one resource policy.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_resource_policy", errcode.Update)}
}

// SetDefaultOperation is the update of a policy that sets is_user_default or is_project_default:
// a superadmin only, beside UPDATE on the policy.
func SetDefaultOperation() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: operation(rbac.PermissionUpdate, "set_resource_policy_default", errcode.Update)}
}

// PurgeOperation is the purge of one resource policy.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_resource_policy", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_resource_policies", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_resource_policies", errcode.Purge)}
}

// FilterByUsersOperation is the read of the users a scoped search relates through its users
// filter: READ of each user.
func FilterByUsersOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "filter_resource_policies_by_users", CodeOperation: errcode.Search,
	}}
}

// FilterByProjectsOperation is the read of the projects a scoped search relates through its
// projects filter: READ of each project.
func FilterByProjectsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "filter_resource_policies_by_projects", CodeOperation: errcode.Search,
	}}
}

// FilterByDomainsOperation is the read of the domains a scoped search relates through its
// domains filter: READ of each domain.
func FilterByDomainsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.DomainKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "filter_resource_policies_by_domains", CodeOperation: errcode.Search,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
