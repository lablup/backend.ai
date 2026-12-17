package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// domainFairShareResolvers is the part of the Resolver the DomainFairShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type domainFairShareResolvers struct {
	// DomainFairShares runs the operations of the DomainFairShare.
	DomainFairShares fairshareapi.DomainOps
}

func (*domainFairShareResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[domainFairShareTypeName] = dataloadgen.NewLoader(r.domainFairShareNodes, opts...)
}

// UseDomainFairShares gives the resolver the Ops of the DomainFairShares.
func (r *Resolver) UseDomainFairShares(ops fairshareapi.DomainOps) { r.DomainFairShares = ops }

func domainFairShareNode(v fairshare.DomainShare) *gen.DomainFairShare {
	return &gen.DomainFairShare{
		ID:                  compat.EncodePairID(domainFairShareTypeName, v.ResourceGroupID.UUID(), v.DomainID.UUID()),
		ResourceGroupID:     v.ResourceGroupID.UUID(),
		DomainID:            v.DomainID.UUID(),
		Weight:              decimalOutPtr(v.Weight),
		EffectiveWeight:     decimalOut(v.EffectiveWeight),
		CalculationSnapshot: snapshotOut(v.Snapshot),
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
	}
}

func domainFairSharePageOf(res query.Result[fairshare.DomainShare]) *gen.DomainFairSharePage {
	out := &gen.DomainFairSharePage{Items: make([]*gen.DomainFairShare, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = domainFairShareNode(v)
	}
	return out
}

func domainFairShareNodesOf(vs []fairshare.DomainShare) []*gen.DomainFairShare {
	out := make([]*gen.DomainFairShare, len(vs))
	for i, v := range vs {
		out[i] = domainFairShareNode(v)
	}
	return out
}

func (r *Resolver) domainFairShareNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []fairshare.DomainKey
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, fairshare.DomainKey{ResourceGroupID: resourceGroupID(k.First), DomainID: domainID(k.Second)})
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.DomainFairShares.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[fairshare.DomainKey]*gen.DomainFairShare, len(res.Successes))
	for _, v := range res.Successes {
		found[fairshare.DomainKey{ResourceGroupID: v.ResourceGroupID, DomainID: v.DomainID}] = domainFairShareNode(v)
	}
	for i, k := range keys {
		if !k.isRow() {
			if n, ok := found[fairshare.DomainKey{ResourceGroupID: resourceGroupID(k.First), DomainID: domainID(k.Second)}]; ok {
				out[i] = n
			}
		}
	}
	return out, nil
}

func domainAdminFilter(f gen.AdminDomainFairShareFilter) fairshare.Filter {
	out := fairShareFilter{resourceGroup: f.ResourceGroupID, domain: f.DomainID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	out.And = nestFairShareFilters(f.And, domainAdminFilter)
	out.Or = nestFairShareFilters(f.Or, domainAdminFilter)
	out.Not = nestFairShareFilters(f.Not, domainAdminFilter)
	return out
}

func domainScopedFilter(f gen.ScopedDomainFairShareFilter) fairshare.Filter {
	out := fairShareFilter{resourceGroup: f.ResourceGroupID, domain: f.DomainID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	out.And = nestFairShareFilters(f.And, domainScopedFilter)
	out.Or = nestFairShareFilters(f.Or, domainScopedFilter)
	out.Not = nestFairShareFilters(f.Not, domainScopedFilter)
	return out
}

func domainOrderKeys(list []*gen.DomainFairShareOrderBy) []orderKey {
	if list == nil {
		return nil
	}
	out := make([]orderKey, 0, len(list))
	for _, o := range list {
		out = append(out, orderKey{factor: o.FairShareFactor, createdAt: o.CreatedAt})
	}
	return out
}

func (r *Resolver) domainFairShareSearchOf(ctx context.Context, f fairshare.Filter, orderBy []*gen.DomainFairShareOrderBy, limit, offset *int) (fairshare.SearchInput, error) {
	return fairShareSearch(ctx, f, domainOrderKeys(orderBy), limit, offset)
}

// DomainFairSharesOfResourceGroup is the scoped search of the DomainFairShares of one resource group.
func (r *Resolver) DomainFairSharesOfResourceGroup(ctx context.Context, rg uuid.UUID, f *gen.DomainFairShareFilter, orderBy []*gen.DomainFairShareOrderBy, limit, offset *int) (*gen.DomainFairSharePage, error) {
	var filter fairshare.Filter
	if f != nil {
		filter = fairShareFilter{resourceGroup: f.ResourceGroupID, domain: f.DomainID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	}
	in, err := r.domainFairShareSearchOf(ctx, filter, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	res, err := r.DomainFairShares.ScopedSearch(ctx, inResourceGroup(rg, in))
	if err != nil {
		return nil, err
	}
	return domainFairSharePageOf(res), nil
}
