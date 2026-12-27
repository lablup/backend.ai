package devicemodel

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a device model the gate decides.

// GetOperation is the get of one device model.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation("get_device_model", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation("bulk_get_device_models", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation("search_device_models", errcode.Search)}
}

// PublicSearchOperation is the search in the public scope.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation("public_search_device_models", errcode.Search)}
}

func operation(action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: rbac.PermissionRead, ActionName: action, CodeOperation: code}
}
