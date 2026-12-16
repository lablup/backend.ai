package usagebucket

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func operation(t entity.Type, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: t, Permission: rbac.PermissionRead, ActionName: action, CodeOperation: code}
}

// SearchOperation is the global READ of the usage buckets of the kind: a superadmin or a
// monitor reads the rows of every resource group, deleted ones included.
func SearchOperation(k Kind) rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(k.Type(), "search_"+string(k.Type())+"s", errcode.Search)}
}

// AggregateOperation is the global READ of the usage buckets of the kind for an aggregate.
func AggregateOperation(k Kind) rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(k.Type(), "aggregate_"+string(k.Type())+"s", errcode.Search)}
}

// ScopedSearchOperation is the READ of the resource group that owns the buckets.
func ScopedSearchOperation(k Kind) rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(entity.ResourceGroupKind{}.Type(), "search_"+string(k.Type())+"s", errcode.Search)}
}

// BulkGetOperation is the READ of the resource group of each bucket a bulk get names.
func BulkGetOperation(k Kind) rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(entity.ResourceGroupKind{}.Type(), "bulk_get_"+string(k.Type())+"s", errcode.Read)}
}
