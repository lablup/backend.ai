// Package ingressgatewayapi holds the operations of the ingress gateway the REST handler and the GraphQL
// resolver call.
package ingressgatewayapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the ingress gateway the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[ingressgateway.CreateInput, ingressgateway.IngressGateway]
	capability.Getter[ingressgatewayid.IngressGatewayID, ingressgateway.IngressGateway]
	Update(ctx context.Context, id ingressgatewayid.IngressGatewayID, in ingressgateway.UpdateInput) (ingressgateway.IngressGateway, error)
	Purge(ctx context.Context, id ingressgatewayid.IngressGatewayID) (ingressgateway.IngressGateway, error)
	GlobalSearch(ctx context.Context, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error)
	SearchOfExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error)
	ListUnderGroup(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error)
	ListUnderExecutionEnvironment(ctx context.Context, id entity.ExecutionEnvironmentID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error)
	ListUnderDomain(ctx context.Context, id entity.DomainID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error)
	ListUnderProject(ctx context.Context, id entity.ProjectID, resourceGroup *entity.ResourceGroupID, in ingressgateway.SearchInput) (query.Result[ingressgateway.IngressGateway], error)
}

// InvalidFilter is the invalid input of a filter or an order the searches cannot apply.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(ingressgateway.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
