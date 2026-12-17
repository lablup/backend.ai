package resourcegroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ListSessionsOperation is the list of the sessions under several resource groups: the READ of
// each resource group and the READ of each session.
func ListSessionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_resource_group_sessions", errcode.Search)}
}

// RelatedReadOperation is the READ of the sessions and deployments that a filter of the scoped
// search of resource groups reads: a session or a deployment the acting user may not read does
// not count for the filter.
func RelatedReadOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "search_resource_group_by_related", errcode.Search)}
}

// SessionLists is the answer of the list of the sessions under several resource groups: one
// page for each resource group the acting user may read, and the groups it may not in Failed.
type SessionLists = query.Partial[entity.ResourceGroupID, SessionList]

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

// SessionList is the page of the session ids of one resource group: the sessions of the group
// the acting user may read.
type SessionList struct {
	ResourceGroupID entity.ResourceGroupID
	Page            query.Result[entity.SessionID]
}
