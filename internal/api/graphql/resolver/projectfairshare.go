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

// projectFairShareResolvers is the part of the Resolver the ProjectFairShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type projectFairShareResolvers struct {
	// ProjectFairShares runs the operations of the ProjectFairShare.
	ProjectFairShares fairshareapi.ProjectOps
}

func (*projectFairShareResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[projectFairShareTypeName] = dataloadgen.NewLoader(r.projectFairShareNodes, opts...)
}

// UseProjectFairShares gives the resolver the Ops of the ProjectFairShares.
func (r *Resolver) UseProjectFairShares(ops fairshareapi.ProjectOps) { r.ProjectFairShares = ops }

func projectFairShareNode(v fairshare.ProjectShare) *gen.ProjectFairShare {
	return &gen.ProjectFairShare{
		ID:                  compat.EncodePairID(projectFairShareTypeName, v.ResourceGroupID.UUID(), v.ProjectID.UUID()),
		ResourceGroupID:     v.ResourceGroupID.UUID(),
		ProjectID:           v.ProjectID.UUID(),
		Weight:              decimalOutPtr(v.Weight),
		EffectiveWeight:     decimalOut(v.EffectiveWeight),
		CalculationSnapshot: snapshotOut(v.Snapshot),
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
	}
}

func projectFairSharePageOf(res query.Result[fairshare.ProjectShare]) *gen.ProjectFairSharePage {
	out := &gen.ProjectFairSharePage{Items: make([]*gen.ProjectFairShare, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = projectFairShareNode(v)
	}
	return out
}

func projectFairShareNodesOf(vs []fairshare.ProjectShare) []*gen.ProjectFairShare {
	out := make([]*gen.ProjectFairShare, len(vs))
	for i, v := range vs {
		out[i] = projectFairShareNode(v)
	}
	return out
}

func (r *Resolver) projectFairShareNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []fairshare.ProjectKey
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, fairshare.ProjectKey{ResourceGroupID: resourceGroupID(k.First), ProjectID: projectID(k.Second)})
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.ProjectFairShares.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[fairshare.ProjectKey]*gen.ProjectFairShare, len(res.Successes))
	for _, v := range res.Successes {
		found[fairshare.ProjectKey{ResourceGroupID: v.ResourceGroupID, ProjectID: v.ProjectID}] = projectFairShareNode(v)
	}
	for i, k := range keys {
		if !k.isRow() {
			if n, ok := found[fairshare.ProjectKey{ResourceGroupID: resourceGroupID(k.First), ProjectID: projectID(k.Second)}]; ok {
				out[i] = n
			}
		}
	}
	return out, nil
}

func projectAdminFilter(f gen.AdminProjectFairShareFilter) fairshare.Filter {
	out := fairShareFilter{resourceGroup: f.ResourceGroupID, project: f.ProjectID, domain: f.DomainID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	out.And = nestFairShareFilters(f.And, projectAdminFilter)
	out.Or = nestFairShareFilters(f.Or, projectAdminFilter)
	out.Not = nestFairShareFilters(f.Not, projectAdminFilter)
	return out
}

func projectScopedFilter(f gen.ScopedProjectFairShareFilter) fairshare.Filter {
	out := fairShareFilter{resourceGroup: f.ResourceGroupID, project: f.ProjectID, domain: f.DomainID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	out.And = nestFairShareFilters(f.And, projectScopedFilter)
	out.Or = nestFairShareFilters(f.Or, projectScopedFilter)
	out.Not = nestFairShareFilters(f.Not, projectScopedFilter)
	return out
}

func projectOrderKeys(list []*gen.ProjectFairShareOrderBy) []orderKey {
	if list == nil {
		return nil
	}
	out := make([]orderKey, 0, len(list))
	for _, o := range list {
		out = append(out, orderKey{factor: o.FairShareFactor, createdAt: o.CreatedAt})
	}
	return out
}

func (r *Resolver) projectFairShareSearchOf(ctx context.Context, f fairshare.Filter, orderBy []*gen.ProjectFairShareOrderBy, limit, offset *int) (fairshare.SearchInput, error) {
	return fairShareSearch(ctx, f, projectOrderKeys(orderBy), limit, offset)
}

// ProjectFairSharesOfResourceGroup is the scoped search of the ProjectFairShares of one resource group.
func (r *Resolver) ProjectFairSharesOfResourceGroup(ctx context.Context, rg uuid.UUID, f *gen.ProjectFairShareFilter, orderBy []*gen.ProjectFairShareOrderBy, limit, offset *int) (*gen.ProjectFairSharePage, error) {
	var filter fairshare.Filter
	if f != nil {
		filter = fairShareFilter{resourceGroup: f.ResourceGroupID, project: f.ProjectID, domain: f.DomainID, factor: f.FairShareFactor, lastCalculated: f.LastCalculatedAt}.filter()
	}
	in, err := r.projectFairShareSearchOf(ctx, filter, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	res, err := r.ProjectFairShares.ScopedSearch(ctx, inResourceGroup(rg, in))
	if err != nil {
		return nil, err
	}
	return projectFairSharePageOf(res), nil
}
