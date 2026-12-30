package ingressgatewaygroup

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// RelationFilter is the filter of the relations of an ingress gateway group. The conditions that are set
// apply together.
type RelationFilter struct {
	HolderID              *query.UUIDFilter
	IngressGatewayGroupID *query.UUIDFilter
}

// RelationSearchInput is the input of the search of the domains or the projects allowed to use an
// ingress gateway group. The order is the id of the domain or project.
type RelationSearchInput struct {
	Filter RelationFilter
	Page   query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in RelationSearchInput) OffsetPage() query.Page { return in.Page }

// SearchHoldersOperation is the search of the domains or the projects allowed to use an ingress gateway
// group: the READ of domains or projects in the global scope.
func SearchHoldersOperation[K HolderKind]() rbac.ScopeOp {
	var k K
	return rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: k.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingress_gateway_group_" + string(k.Type()) + "s", CodeOperation: errcode.Search,
	}}
}
