package resourcegroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ListSessionsOperation is the list of the sessions under each of several resource groups: the
// READ bit of the session type in each resource group as a scope.
func ListSessionsOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "list_resource_group_sessions", CodeOperation: errcode.Search,
	}}
}

// SessionListInput is the input of the list of the sessions under several resource groups.
// Each resource group has its own page: Filter, Order, Page and Skip apply to each of them. F
// is the session filter and O the session order field; the domain of the session is not
// imported here.
type SessionListInput[F any, O comparable] struct {
	ResourceGroups []entity.ResourceGroupID
	Filter         F
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[O]
	Page  query.Page
	Skip  query.Skip
}

// SessionList is the page of the session ids of one resource group; it is empty for a resource
// group in which the caller may not read sessions.
type SessionList struct {
	ResourceGroupID entity.ResourceGroupID
	Page            query.Result[entity.SessionID]
}
