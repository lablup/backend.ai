// Package ingressgatewaygroupapi holds the operations of the ingress gateway group the REST handler and the
// GraphQL resolver call, and the input conversion they share.
package ingressgatewaygroupapi

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the ingress gateway group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[ingressgatewaygroup.CreateInput, ingressgatewaygroup.IngressGatewayGroup]
	capability.Getter[ingressgatewaygroupid.IngressGatewayGroupID, ingressgatewaygroup.IngressGatewayGroup]
	Update(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgatewaygroup.UpdateInput) (ingressgatewaygroup.IngressGatewayGroup, error)
	Purge(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID) (ingressgatewaygroup.IngressGatewayGroup, error)
	GlobalSearch(ctx context.Context, in ingressgatewaygroup.SearchInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error)
	SearchUsable(ctx context.Context, id entity.ProjectID, in ingressgatewaygroup.SearchInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error)
	SearchAllowed(ctx context.Context, scope ingressgatewaygroup.Scope, in ingressgatewaygroup.SearchInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error)
	SearchDomains(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgatewaygroup.RelationSearchInput) (query.Result[ingressgatewaygroup.DomainRelation], error)
	SearchProjects(ctx context.Context, id ingressgatewaygroupid.IngressGatewayGroupID, in ingressgatewaygroup.RelationSearchInput) (query.Result[ingressgatewaygroup.ProjectRelation], error)
	LinkDomain(ctx context.Context, item ingressgatewaygroup.DomainRelation) (ingressgatewaygroup.DomainRelation, error)
	UnlinkDomain(ctx context.Context, item ingressgatewaygroup.DomainRelation) (ingressgatewaygroup.DomainRelation, error)
	LinkProject(ctx context.Context, item ingressgatewaygroup.ProjectRelation) (ingressgatewaygroup.ProjectRelation, error)
	UnlinkProject(ctx context.Context, item ingressgatewaygroup.ProjectRelation) (ingressgatewaygroup.ProjectRelation, error)
}

// ClientNetworks parses the allowed client IPs of a create or an update, op: an address is
// the network of that address. Whether a network is a valid one is the rule of the domain input.
func ClientNetworks(op errcode.Operation, ss []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil || a.Zone() != "" {
				return nil, errcode.NewEntity(ingressgatewaygroup.Type(), op, errcode.InvalidInput).
					WithMsg(fmt.Sprintf("%q is not an address or a network", s))
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out[i] = p
	}
	return out, nil
}

// InvalidFilter is the invalid input of a filter or an order the searches cannot apply.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(ingressgatewaygroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
