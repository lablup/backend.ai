package ingressfrontendstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchIngressesOfGroup reads one page of the ingresses with a frontend in an ingress gateway
// group, with the READ of the group. An ingress the acting user may not read is in neither the
// page nor the total.
func (s *Store) SearchIngressesOfGroup(ctx context.Context, group ingressgatewaygroup.IngressGatewayGroupID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error) {
	return s.ingressesUnder(ctx, parentIngressRead{
		s: s, parent: ingressParent{id: group.Runtime()}, op: ingressfrontend.SearchIngressesOfGroupOperation(),
		where: usesGroup(group), in: in,
	})
}

// SearchIngressesOfGateway reads one page of the ingresses that use an ingress gateway, with the
// READ of it: those with a frontend in its group whose target runs in its execution environment.
// An ingress the acting user may not read is in neither the page nor the total.
func (s *Store) SearchIngressesOfGateway(ctx context.Context, gateway ingressgateway.IngressGatewayID, in ingressfrontend.IngressSearchInput) (query.Result[ingressfrontend.Ingress], error) {
	return s.ingressesUnder(ctx, gatewayIngressRead{
		parentIngressRead: parentIngressRead{
			s: s, parent: ingressParent{id: gateway.Runtime()}, op: ingressfrontend.SearchIngressesOfGatewayOperation(), in: in,
		},
		gateway: gateway,
	})
}

// gatewayIngressRead is the search under an ingress gateway, whose condition is read from its row.
type gatewayIngressRead struct {
	parentIngressRead
	gateway ingressgateway.IngressGatewayID
}

func (r gatewayIngressRead) Read(ctx context.Context, tx pgx.Tx, parents []ingressParent, readable search.Cond) ([]query.Result[ingressfrontend.Ingress], error) {
	place, found, err := db.Optional(r.s.q.GetIngressGatewayPlace(ctx, tx, r.gateway))
	if err != nil {
		return nil, db.TranslateError(err, ingressgateway.Kind{}.Type(), errcode.Search)
	}
	// An ingress gateway that does not exist, or one the worker does not use, has no ingress.
	r.where = search.In(schema.IngressesID, []ingress.IngressID{})
	if found {
		r.where = search.And(usesGroup(place.IngressGatewayGroupID), runsIn(place.ExecutionEnvironmentID))
	}
	return r.parentIngressRead.Read(ctx, tx, parents, readable)
}

// usesGroup matches the ingresses with a frontend that has an address in the group: its current
// one, of a releasing frontend too, or the previous one that is still open. The worker reads a
// previous address as open only once the frontend has a url.
func usesGroup(group ingressgatewaygroup.IngressGatewayGroupID) search.Cond {
	return search.Reach([]search.Link{{Child: schema.IngressFrontendsIngressID, Parent: schema.IngressesID}}, search.Or(
		search.Eq(schema.IngressFrontendsIngressGatewayGroupID, group),
		search.And(
			search.Eq(schema.IngressFrontendsPreviousIngressGatewayGroupID, group),
			search.Not(search.IsNull(schema.IngressFrontendsURL)),
		),
	))
}

// runsIn matches the ingresses whose target has a resource group of the execution environment,
// as the worker chooses the ingress gateway of a frontend. A resource group with none matches no
// ingress gateway.
func runsIn(env entity.ExecutionEnvironmentID) search.Cond {
	of := func(typ entity.Type, id, resourceGroup schema.AnyCol) search.Cond {
		return search.And(
			search.Eq(schema.IngressesEntityType, string(typ)),
			search.Reach([]search.Link{
				{Child: id, Parent: schema.IngressesEntityID},
				{Child: schema.ResourceGroupsID, Parent: resourceGroup},
			}, search.Eq(schema.ResourceGroupsExecutionEnvironmentID, env)),
		)
	}
	return search.Or(
		of(entity.DeploymentKind{}.Type(), schema.DeploymentsID, schema.DeploymentsResourceGroupID),
		of(entity.SessionKind{}.Type(), schema.SessionsID, schema.SessionsResourceGroupID),
	)
}
