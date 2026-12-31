package ingressfrontend

import (
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// SearchIngressesOfGroupOperation is the search of the ingresses of one ingress gateway group:
// the READ of the group, then of each ingress.
func SearchIngressesOfGroupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: ingressgatewaygroup.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingresses", CodeOperation: errcode.Search,
	}}
}

// SearchIngressesOfGatewayOperation is the search of the ingresses of one ingress gateway: the
// READ of the ingress gateway, then of each ingress.
func SearchIngressesOfGatewayOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: ingressgateway.Kind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "search_ingresses", CodeOperation: errcode.Search,
	}}
}
