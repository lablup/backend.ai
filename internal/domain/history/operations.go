package history

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

const searchAction = "search_transition_histories"

// SearchOperation is the global search: the global READ of the history records.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: TypeOfRecord(), Permission: rbac.PermissionRead, ActionName: searchAction, CodeOperation: errcode.Search,
	}}
}

// ScopedSearchOperation is the READ of the target, the owner of the records it reads.
func ScopedSearchOperation(target entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: target, Permission: rbac.PermissionRead, ActionName: searchAction, CodeOperation: errcode.Search,
	}}
}
