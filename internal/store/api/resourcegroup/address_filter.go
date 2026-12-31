package resourcegroupstore

// The openToPublic and url conditions on the ingress frontends of a deployment (BEP-1092).
// Keep them the same in the deployment, project and resource group stores.

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// openToPublicCond matches the deployments that have, or with open false do not have, an
// ingress frontend in a group of the public purpose or with an open previous address of one (the
// frontend has a URL), releasing ones included: openToPublic of ingressfrontend.PublicAddressOf.
func openToPublicCond(open bool) search.Cond {
	public := search.Eq(schema.IngressGatewayGroupsPurpose, string(ingressgatewaygroup.PurposePublic))
	current := search.Reach([]search.Link{
		{Child: schema.IngressGatewayGroupsID, Parent: schema.IngressFrontendsIngressGatewayGroupID},
	}, public)
	previous := search.And(search.Not(search.IsNull(schema.IngressFrontendsURL)), search.Reach([]search.Link{
		{Child: schema.IngressGatewayGroupsID, Parent: schema.IngressFrontendsPreviousIngressGatewayGroupID},
	}, public))
	out := search.Reach(frontendLinks(), search.Or(current, previous))
	if !open {
		return search.Not(out)
	}
	return out
}

// urlCond matches the deployments by the address of any of their ingress frontends, the
// releasing ones left out (search.MatchReached).
func urlCond(f query.StringFilter) search.Cond {
	live := search.Not(search.Eq(schema.IngressFrontendsState, string(ingressfrontend.StateReleasing)))
	return search.MatchReached(frontendLinks(), live, schema.IngressFrontendsURL, f)
}

// frontendLinks reach the ingress frontends of a deployment through its backends.
func frontendLinks() []search.Link {
	return []search.Link{
		{Child: schema.IngressBackendsEntityID, Parent: schema.DeploymentsID,
			Where: search.Eq(schema.IngressBackendsEntityType, string(entity.DeploymentKind{}.Type()))},
		{Child: schema.IngressFrontendsIngressID, Parent: schema.IngressBackendsIngressID},
	}
}
