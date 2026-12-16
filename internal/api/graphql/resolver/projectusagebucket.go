package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/usagebucketapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

const projectUsageBucketTypeName = "ProjectUsageBucket"

// projectUsageBucketResolvers is the part of the Resolver the ProjectUsageBucket resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type projectUsageBucketResolvers struct {
	// ProjectUsageBuckets runs the operations of the ProjectUsageBucket.
	ProjectUsageBuckets usagebucketapi.Ops
}

// UseProjectUsageBuckets sets the operations of the ProjectUsageBucket.
func (r *Resolver) UseProjectUsageBuckets(ops usagebucketapi.Ops) { r.ProjectUsageBuckets = ops }

func (*projectUsageBucketResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[projectUsageBucketTypeName] = dataloadgen.NewLoader(r.projectUsageBucketNodes, opts...)
}

// projectUsageBucketNodes is the batch function of the ProjectUsageBucket node loader: one read of the
// buckets of the keys under the READ of the resource group of each.
func (r *Resolver) projectUsageBucketNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return usageBucketNodes(ctx, r.ProjectUsageBuckets, keys, projectUsageBucketNode)
}

func projectUsageBucketNode(b usagebucket.Bucket) *gen.ProjectUsageBucket {
	return &gen.ProjectUsageBucket{
		ID:                 compat.EncodeRelayID(projectUsageBucketTypeName, b.ID),
		FieldID:            b.ID,
		ResourceGroupID:    b.ResourceGroupID.UUID(),
		DomainID:           b.DomainID.UUID(),
		ProjectID:          b.ProjectID.UUID(),
		PeriodStart:        usageDate(b.PeriodStart),
		PeriodEnd:          usageDate(b.PeriodEnd),
		ResourceUsage:      usageQuantities(b.ResourceUsage()),
		CapacitySnapshot:   usageQuantities(b.CapacitySnapshot()),
		AverageDailyUsage:  usageQuantities(b.AverageDailyUsage()),
		UsageCapacityRatio: usageQuantities(b.UsageCapacityRatio()),
		CreatedAt:          b.CreatedAt,
		UpdatedAt:          b.UpdatedAt,
	}
}

func projectUsageBucketPage(res query.Result[usagebucket.Bucket]) *gen.ProjectUsageBucketPage {
	out := &gen.ProjectUsageBucketPage{Items: make([]*gen.ProjectUsageBucket, 0, len(res.Items)), TotalCount: res.Total}
	for _, b := range res.Items {
		out.Items = append(out.Items, projectUsageBucketNode(b))
	}
	return out
}

// searchProjectUsageBuckets reads one page of the buckets of the resource groups named, or of every
// resource group when scopes is nil.
func (r *Resolver) searchProjectUsageBuckets(ctx context.Context, scopes []entity.ResourceGroupID, f usagebucket.Filter, orderBy []*gen.ProjectUsageBucketOrderBy, limit, offset *int) (*gen.ProjectUsageBucketPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := usagebucket.SearchInput{Filter: f, Page: page, Skip: pageSkip(ctx)}
	in.Order = usageSearchOrders(orderBy, func(o gen.ProjectUsageBucketOrderBy) [2]*gen.OrderDirection {
		return [2]*gen.OrderDirection{o.PeriodStart, o.CreatedAt}
	})
	var res query.Result[usagebucket.Bucket]
	if scopes == nil {
		res, err = r.ProjectUsageBuckets.GlobalSearch(ctx, in)
	} else {
		res, err = r.ProjectUsageBuckets.ScopedSearch(ctx, scopes, in)
	}
	if err != nil {
		return nil, err
	}
	return projectUsageBucketPage(res), nil
}

// resourceGroupProjectUsageBuckets is the list of the buckets under a resource group: the search of
// the resource group as the only scope.
func (r *Resolver) resourceGroupProjectUsageBuckets(ctx context.Context, id uuid.UUID, filter *gen.ProjectUsageBucketFilter, orderBy []*gen.ProjectUsageBucketOrderBy, limit, offset *int) (*gen.ProjectUsageBucketPage, error) {
	var f usagebucket.Filter
	if filter != nil {
		var err error
		if f, err = projectUsageBucketFilter(*filter); err != nil {
			return nil, err
		}
	}
	return r.searchProjectUsageBuckets(ctx, usageScopes([]uuid.UUID{id}), f, orderBy, limit, offset)
}

func adminProjectUsageBucketFilter(f gen.AdminProjectUsageBucketFilter) (usagebucket.Filter, error) {
	out, err := usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedProjectUsageBucketFilters(f.And, adminProjectUsageBucketFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedProjectUsageBucketFilters(f.Or, adminProjectUsageBucketFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedProjectUsageBucketFilters(f.Not, adminProjectUsageBucketFilter)
	return out, err
}

func scopedProjectUsageBucketFilter(f gen.ScopedProjectUsageBucketFilter) (usagebucket.Filter, error) {
	out, err := usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedProjectUsageBucketFilters(f.And, scopedProjectUsageBucketFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedProjectUsageBucketFilters(f.Or, scopedProjectUsageBucketFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedProjectUsageBucketFilters(f.Not, scopedProjectUsageBucketFilter)
	return out, err
}

func projectUsageBucketFilter(f gen.ProjectUsageBucketFilter) (usagebucket.Filter, error) {
	return usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
}

func nestedProjectUsageBucketFilters[F any](list []*F, convert func(F) (usagebucket.Filter, error)) ([]usagebucket.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]usagebucket.Filter, len(list))
	for i, f := range list {
		c, err := convert(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// aggregateProjectUsageBuckets counts the buckets and sums their usage, in total and for each group.
func (r *Resolver) aggregateProjectUsageBuckets(ctx context.Context, f usagebucket.Filter, groupBy *gen.ProjectUsageBucketGroupBy, orderBy []*gen.ProjectUsageBucketAggregateOrderBy, limit *int) (*gen.ProjectUsageBucketAggregate, error) {
	in := usagebucket.AggregateInput{Filter: f, Limit: limit}
	var err error
	if groupBy != nil {
		if in.GroupBy, err = usageGroupBy(usagebucket.KindProject, groupBy.PeriodStart, groupBy.SlotName, groupBy.ProjectID); err != nil {
			return nil, err
		}
	}
	if orderBy != nil {
		keys := make([]usagebucketapi.AggregateOrder, len(orderBy))
		for i, o := range orderBy {
			keys[i] = usagebucketapi.AggregateOrder{
				PeriodStart: usageDirection(o.PeriodStart), SlotName: usageDirection(o.SlotName), Target: usageDirection(o.ProjectID),
				Count: usageDirection(o.Count), UsageSum: usageDirection(o.ResourceUsageSum),
				UsageMin: usageDirection(o.ResourceUsageMin), UsageMax: usageDirection(o.ResourceUsageMax),
			}
		}
		in.Order = usagebucketapi.Orders(keys)
	}
	res, err := r.ProjectUsageBuckets.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &gen.ProjectUsageBucketAggregate{
		Total:  &gen.ProjectUsageBucketAggregateValues{Count: res.Total.Count, ResourceUsage: usageDecimal(usagebucketapi.UsageOf(res.Total))},
		Groups: make([]*gen.ProjectUsageBucketAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		k := usagebucketapi.KeyOf(in.GroupBy, g.Keys)
		out.Groups = append(out.Groups, &gen.ProjectUsageBucketAggregateGroup{
			Key:           &gen.ProjectUsageBucketGroupKey{PeriodStart: k.PeriodStart, SlotName: k.SlotName, ProjectID: k.Target},
			Count:         g.Values.Count,
			ResourceUsage: usageDecimal(usagebucketapi.UsageOf(g.Values)),
		})
	}
	return out, nil
}
