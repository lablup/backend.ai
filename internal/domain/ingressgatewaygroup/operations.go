package ingressgatewaygroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_ingress_gateway_group", errcode.Create)}
}

// GetOperation is the get of one ingress gateway group.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_ingress_gateway_group", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_ingress_gateway_groups", errcode.Read)}
}

// UpdateOperation is the update of one ingress gateway group.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_ingress_gateway_group", errcode.Update)}
}

// PurgeOperation is the purge of one ingress gateway group.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_ingress_gateway_group", errcode.Purge)}
}

// SearchOperation is the search of all ingress gateway groups: the global READ.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_ingress_gateway_groups", errcode.Search)}
}

// SearchUsableOperation is the search of the ingress gateway groups a project may use: the READ of the
// project.
func SearchUsableOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_project_usable_ingress_gateway_groups", CodeOperation: errcode.Search,
	}}
}

// SearchAllowedOperation is the search of the ingress gateway groups allowed to a domain or a project:
// the bit for the ingress gateway group type in the domain or project.
func SearchAllowedOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_allowed_ingress_gateway_groups", errcode.Search)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
