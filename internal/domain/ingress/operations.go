package ingress

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_ingress", errcode.Create)}
}

// GetOperation is the get of one ingress.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_ingress", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_ingresses", errcode.Read)}
}

// UpdateOperation is the update of one ingress.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_ingress", errcode.Update)}
}

// PurgeOperation is the purge of one ingress.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_ingress", errcode.Purge)}
}

// ListUnderOperation is the list of the ingresses under an ingress group or an execution
// environment: the READ of ingresses in the global scope.
func ListUnderOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_ingresses_under", errcode.Search)}
}

// SearchOperation is the search of all ingresses, and of those of an ingress group or an
// execution environment: the global READ.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_ingresses", errcode.Search)}
}

// GroupReadOperation is the READ of the ingress group a create names.
func GroupReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: ingressgroup.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_ingress_group_for_ingress", CodeOperation: errcode.Create,
	}}
}

// ClusterReadOperation is the READ of the execution environment a create names.
func ClusterReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.ExecutionEnvironmentKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_execution_environment_for_ingress", CodeOperation: errcode.Create,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
