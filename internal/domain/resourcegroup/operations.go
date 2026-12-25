package resourcegroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a resource group the gate decides and the audit record names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_resource_group", errcode.Create)}
}

// GetOperation is the get of one resource group.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_resource_group", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_resource_groups", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_resource_groups", errcode.Search)}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_resource_groups", errcode.Search)}
}

// FilterRelatedOperation is the READ of the domains, projects, users, sessions and deployments
// that a filter of the scoped search or the usable search of resource groups reads: one the
// acting user may not read does not count for the filter.
func FilterRelatedOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "filter_resource_groups", errcode.Search)}
}

// UpdateOperation is the update of one resource group.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_resource_group", errcode.Update)}
}

// ChangeProfileOperation is the superadmin gate of an update that sets the scheduling profile or
// the session profile.
func ChangeProfileOperation() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: operation(rbac.PermissionUpdate, "change_resource_group_profile", errcode.Update)}
}

// PurgeOperation is the purge of one resource group.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_resource_group", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_resource_groups", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_resource_groups", errcode.Purge)}
}

// ClusterReadOperation is the READ of the execution environment a create or an update names.
func ClusterReadOperation(code errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.ExecutionEnvironmentKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_execution_environment_for_resource_group", CodeOperation: code,
	}}
}

// InfoOperation is the read of the resources of resource groups. It needs the read of each.
func InfoOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "get_resource_group_info", errcode.Read)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
