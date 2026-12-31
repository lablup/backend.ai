// Package ingressfrontendapi holds the operations of the ingress frontend the APIs call.
package ingressfrontendapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the ingress frontends. The store methods document the permission and
// the failures of each.
type Ops interface {
	CreateIngress(ctx context.Context, in ingressfrontend.CreateIngressInput) (ingressfrontend.Ingress, error)
	CreateSessionIngress(ctx context.Context, in ingressfrontend.CreateSessionIngressInput) (ingressfrontend.Ingress, error)
	PurgeIngress(ctx context.Context, id ingress.IngressID) (ingressfrontend.Ingress, error)
	CreateFrontend(ctx context.Context, in ingressfrontend.CreateInput) (ingressfrontend.FrontendInfo, error)
	UpdateFrontend(ctx context.Context, in ingressfrontend.UpdateInput) (ingressfrontend.FrontendInfo, error)
	MoveFrontend(ctx context.Context, in ingressfrontend.MoveInput) (ingressfrontend.FrontendInfo, error)
	PurgeFrontend(ctx context.Context, id ingressfrontendid.FrontendID) (ingressfrontend.FrontendInfo, error)
	GetFrontend(ctx context.Context, id ingressfrontendid.FrontendID) (ingressfrontend.FrontendInfo, error)
	SearchOfTarget(ctx context.Context, target entity.RuntimeID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error)
	SearchOfGroup(ctx context.Context, group ingressgatewaygroupid.IngressGatewayGroupID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error)
	SearchOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.SearchInput) (query.Result[ingressfrontend.FrontendInfo], error)
	AdminSearchIngresses(ctx context.Context, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error)
	SearchIngressesOfProject(ctx context.Context, project entity.ProjectID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error)
	SearchIngressesOfGroup(ctx context.Context, group ingressgatewaygroupid.IngressGatewayGroupID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error)
	SearchIngressesOfGateway(ctx context.Context, gateway ingressgatewayid.IngressGatewayID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error)
	SearchIngressesOfTarget(ctx context.Context, target entity.RuntimeID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error)
	GetIngress(ctx context.Context, id ingress.IngressID) (ingressfrontend.Ingress, error)
	BulkGetIngresses(ctx context.Context, ids []ingress.IngressID) (query.Partial[ingress.IngressID, ingressfrontend.Ingress], error)
}

// InvalidFilter is the invalid input of a filter or an order the searches cannot apply.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(ingressfrontendid.Kind{}.FieldType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
