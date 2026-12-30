package ingressgateway

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_ingress_gateway", errcode.Create)}
}

// GetOperation is the get of one ingress gateway.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_ingress_gateway", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_ingress_gateways", errcode.Read)}
}

// UpdateOperation is the update of one ingress gateway.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_ingress_gateway", errcode.Update)}
}

// PurgeOperation is the purge of one ingress gateway.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_ingress_gateway", errcode.Purge)}
}

// ListUnderOperation is the list of the ingress gateways under an ingress gateway group or an execution
// environment: the READ of ingress gateways in the global scope.
func ListUnderOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_ingress_gateways_under", errcode.Search)}
}

// SearchOperation is the search of all ingress gateways, and of those of an ingress gateway group or an
// execution environment: the global READ.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_ingress_gateways", errcode.Search)}
}

// GroupReadOperation is the READ of the ingress gateway group a create names.
func GroupReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressgatewaygroup.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_ingress_gateway_group_for_ingress_gateway", CodeOperation: errcode.Create,
	}}
}

// ClusterReadOperation is the READ of the execution environment a create names.
func ClusterReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.ExecutionEnvironmentKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_execution_environment_for_ingress_gateway", CodeOperation: errcode.Create,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
