package deployment

import (
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func groupOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: deploymentgroup.Kind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// CreateDeploymentGroupOperation is the create of a group in a project.
func CreateDeploymentGroupOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: groupOperation(rbac.PermissionCreate, "create_deployment_group", errcode.Create)}
}

// GetDeploymentGroupOperation is the get of one group.
func GetDeploymentGroupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: groupOperation(rbac.PermissionRead, "get_deployment_group", errcode.Read)}
}

// BulkGetDeploymentGroupOperation is the partial bulk get of groups.
func BulkGetDeploymentGroupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: groupOperation(rbac.PermissionRead, "partial_bulk_get_deployment_groups", errcode.Read)}
}

// SearchDeploymentGroupsOperation is the search of the groups of the whole table.
func SearchDeploymentGroupsOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: groupOperation(rbac.PermissionRead, "search_deployment_groups", errcode.Search)}
}

// ScopedSearchDeploymentGroupsOperation is the search of the groups of scopes.
func ScopedSearchDeploymentGroupsOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: groupOperation(rbac.PermissionRead, "search_deployment_groups", errcode.Search)}
}

// TerminateDeploymentGroupOperation is the termination request of one group.
func TerminateDeploymentGroupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: groupOperation(rbac.PermissionSoftDelete, "terminate_deployment_group", errcode.SoftDelete)}
}

// PartialBulkTerminateDeploymentGroupOperation is the termination request of one group of a
// partial bulk request.
func PartialBulkTerminateDeploymentGroupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: groupOperation(rbac.PermissionSoftDelete, "partial_bulk_terminate_deployment_groups", errcode.SoftDelete)}
}

// AddDeploymentGroupComponentOperation is the add of a component to a group.
func AddDeploymentGroupComponentOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: groupOperation(rbac.PermissionUpdate, "add_deployment_group_component", errcode.Update)}
}

// RemoveDeploymentGroupComponentOperation is the removal of a component from a group.
func RemoveDeploymentGroupComponentOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: groupOperation(rbac.PermissionUpdate, "remove_deployment_group_component", errcode.Update)}
}

// PurgeDeploymentGroupOperation is the purge of one group.
func PurgeDeploymentGroupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: groupOperation(rbac.PermissionHardDelete, "purge_deployment_group", errcode.Purge)}
}

// PartialBulkPurgeDeploymentGroupOperation is the partial bulk purge of groups.
func PartialBulkPurgeDeploymentGroupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: groupOperation(rbac.PermissionHardDelete, "partial_bulk_purge_deployment_groups", errcode.Purge)}
}

// ComponentCreateOperation is the CREATE of the kind of a component in its project.
func ComponentCreateOperation(kind DeploymentGroupComponentKind) rbac.ScopeOp {
	if kind == ComponentModelDeployment {
		return CreateModelOperation()
	}
	return CreateOperation()
}

// ComponentTerminateOperation is the SOFT_DELETE of the deployment of a component.
func ComponentTerminateOperation(kind DeploymentGroupComponentKind) rbac.SingleOp {
	if kind == ComponentModelDeployment {
		return TerminateModelOperation(false)
	}
	return TerminateOperation(false)
}

// ComponentRemoveOperation is the SOFT_DELETE of the kind of a component whose deployment is
// not made yet, in its project.
func ComponentRemoveOperation(kind DeploymentGroupComponentKind) rbac.ScopeOp {
	return rbac.ScopeOp{Operation: ComponentTerminateOperation(kind).Operation}
}
