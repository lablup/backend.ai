package deployment

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// GetOperation is the get of one deployment.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_deployment", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_deployments", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_deployments", errcode.Search)}
}

// UpdateOperation is the update of one deployment.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_deployment", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_deployments", errcode.Update)}
}

// PurgeOperation is the purge of one deployment.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_deployment", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// TerminateOperation is the termination request of one deployment. A forced one needs the
// permission to hard delete.
func TerminateOperation(force bool) rbac.SingleOp {
	if force {
		return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "force_terminate_deployment", errcode.Purge)}
	}
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "terminate_deployment", errcode.SoftDelete)}
}

// PartialBulkTerminateOperation is the partial bulk termination request.
func PartialBulkTerminateOperation(force bool) rbac.BulkOp {
	if force {
		return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_force_terminate_deployments", errcode.Purge)}
	}
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_terminate_deployments", errcode.SoftDelete)}
}
