// Package ingressgroupapi holds the operations of the ingress group the REST handler and the
// GraphQL resolver call, and the input conversion they share.
package ingressgroupapi

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the ingress group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[ingressgroup.CreateInput, ingressgroup.IngressGroup]
	capability.Getter[ingressgroupid.IngressGroupID, ingressgroup.IngressGroup]
	Update(ctx context.Context, id ingressgroupid.IngressGroupID, in ingressgroup.UpdateInput) (ingressgroup.IngressGroup, error)
	Purge(ctx context.Context, id ingressgroupid.IngressGroupID) (ingressgroup.IngressGroup, error)
	GlobalSearch(ctx context.Context, in ingressgroup.SearchInput) (query.Result[ingressgroup.IngressGroup], error)
	SearchUsable(ctx context.Context, id entity.ProjectID, in ingressgroup.SearchInput) (query.Result[ingressgroup.IngressGroup], error)
	SearchAllowed(ctx context.Context, scope ingressgroup.Scope, in ingressgroup.SearchInput) (query.Result[ingressgroup.IngressGroup], error)
	SearchDomains(ctx context.Context, id ingressgroupid.IngressGroupID, in ingressgroup.RelationSearchInput) (query.Result[ingressgroup.DomainRelation], error)
	SearchProjects(ctx context.Context, id ingressgroupid.IngressGroupID, in ingressgroup.RelationSearchInput) (query.Result[ingressgroup.ProjectRelation], error)
	LinkDomain(ctx context.Context, item ingressgroup.DomainRelation) (ingressgroup.DomainRelation, error)
	UnlinkDomain(ctx context.Context, item ingressgroup.DomainRelation) (ingressgroup.DomainRelation, error)
	LinkProject(ctx context.Context, item ingressgroup.ProjectRelation) (ingressgroup.ProjectRelation, error)
	UnlinkProject(ctx context.Context, item ingressgroup.ProjectRelation) (ingressgroup.ProjectRelation, error)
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
				return nil, errcode.NewEntity(ingressgroup.Type(), op, errcode.InvalidInput).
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
	return errcode.NewEntity(ingressgroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
