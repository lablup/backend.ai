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

const domainUsageBucketTypeName = "DomainUsageBucket"

// domainUsageBucketResolvers is the part of the Resolver the DomainUsageBucket resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type domainUsageBucketResolvers struct {
	// DomainUsageBuckets runs the operations of the DomainUsageBucket.
	DomainUsageBuckets usagebucketapi.Ops
}

// UseDomainUsageBuckets sets the operations of the DomainUsageBucket.
func (r *Resolver) UseDomainUsageBuckets(ops usagebucketapi.Ops) { r.DomainUsageBuckets = ops }

func (*domainUsageBucketResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[domainUsageBucketTypeName] = dataloadgen.NewLoader(r.domainUsageBucketNodes, opts...)
}

// domainUsageBucketNodes is the batch function of the DomainUsageBucket node loader: one read of the
// buckets of the keys under the READ of the resource group of each.
func (r *Resolver) domainUsageBucketNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return usageBucketNodes(ctx, r.DomainUsageBuckets, keys, domainUsageBucketNode)
}

func domainUsageBucketNode(b usagebucket.Bucket) *gen.DomainUsageBucket {
	return &gen.DomainUsageBucket{
		ID:                 compat.EncodeRelayID(domainUsageBucketTypeName, b.ID),
		FieldID:            b.ID,
		ResourceGroupID:    b.ResourceGroupID.UUID(),
		DomainID:           b.DomainID.UUID(),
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

func domainUsageBucketPage(res query.Result[usagebucket.Bucket]) *gen.DomainUsageBucketPage {
	out := &gen.DomainUsageBucketPage{Items: make([]*gen.DomainUsageBucket, 0, len(res.Items)), TotalCount: res.Total}
	for _, b := range res.Items {
		out.Items = append(out.Items, domainUsageBucketNode(b))
	}
	return out
}

// searchDomainUsageBuckets reads one page of the buckets of the resource groups named, or of every
// resource group when scopes is nil.
func (r *Resolver) searchDomainUsageBuckets(ctx context.Context, scopes []entity.ResourceGroupID, f usagebucket.Filter, orderBy []*gen.DomainUsageBucketOrderBy, limit, offset *int) (*gen.DomainUsageBucketPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := usagebucket.SearchInput{Filter: f, Page: page, Skip: pageSkip(ctx)}
	in.Order = usageSearchOrders(orderBy, func(o gen.DomainUsageBucketOrderBy) [2]*gen.OrderDirection {
		return [2]*gen.OrderDirection{o.PeriodStart, o.CreatedAt}
	})
	var res query.Result[usagebucket.Bucket]
	if scopes == nil {
		res, err = r.DomainUsageBuckets.GlobalSearch(ctx, in)
	} else {
		res, err = r.DomainUsageBuckets.ScopedSearch(ctx, scopes, in)
	}
	if err != nil {
		return nil, err
	}
	return domainUsageBucketPage(res), nil
}

// resourceGroupDomainUsageBuckets is the list of the buckets under a resource group: the search of
// the resource group as the only scope.
func (r *Resolver) resourceGroupDomainUsageBuckets(ctx context.Context, id uuid.UUID, filter *gen.DomainUsageBucketFilter, orderBy []*gen.DomainUsageBucketOrderBy, limit, offset *int) (*gen.DomainUsageBucketPage, error) {
	var f usagebucket.Filter
	if filter != nil {
		var err error
		if f, err = domainUsageBucketFilter(*filter); err != nil {
			return nil, err
		}
	}
	return r.searchDomainUsageBuckets(ctx, usageScopes([]uuid.UUID{id}), f, orderBy, limit, offset)
}

func adminDomainUsageBucketFilter(f gen.AdminDomainUsageBucketFilter) (usagebucket.Filter, error) {
	out, err := usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedDomainUsageBucketFilters(f.And, adminDomainUsageBucketFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedDomainUsageBucketFilters(f.Or, adminDomainUsageBucketFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedDomainUsageBucketFilters(f.Not, adminDomainUsageBucketFilter)
	return out, err
}

func scopedDomainUsageBucketFilter(f gen.ScopedDomainUsageBucketFilter) (usagebucket.Filter, error) {
	out, err := usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedDomainUsageBucketFilters(f.And, scopedDomainUsageBucketFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedDomainUsageBucketFilters(f.Or, scopedDomainUsageBucketFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedDomainUsageBucketFilters(f.Not, scopedDomainUsageBucketFilter)
	return out, err
}

func domainUsageBucketFilter(f gen.DomainUsageBucketFilter) (usagebucket.Filter, error) {
	return usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
}

func nestedDomainUsageBucketFilters[F any](list []*F, convert func(F) (usagebucket.Filter, error)) ([]usagebucket.Filter, error) {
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

// aggregateDomainUsageBuckets counts the buckets and sums their usage, in total and for each group.
func (r *Resolver) aggregateDomainUsageBuckets(ctx context.Context, f usagebucket.Filter, groupBy *gen.DomainUsageBucketGroupBy, orderBy []*gen.DomainUsageBucketAggregateOrderBy, limit *int) (*gen.DomainUsageBucketAggregate, error) {
	in := usagebucket.AggregateInput{Filter: f, Limit: limit}
	var err error
	if groupBy != nil {
		if in.GroupBy, err = usageGroupBy(usagebucket.KindDomain, groupBy.PeriodStart, groupBy.SlotName, groupBy.DomainID); err != nil {
			return nil, err
		}
	}
	if orderBy != nil {
		keys := make([]usagebucketapi.AggregateOrder, len(orderBy))
		for i, o := range orderBy {
			keys[i] = usagebucketapi.AggregateOrder{
				PeriodStart: usageDirection(o.PeriodStart), SlotName: usageDirection(o.SlotName), Target: usageDirection(o.DomainID),
				Count: usageDirection(o.Count), UsageSum: usageDirection(o.ResourceUsageSum),
				UsageMin: usageDirection(o.ResourceUsageMin), UsageMax: usageDirection(o.ResourceUsageMax),
			}
		}
		in.Order = usagebucketapi.Orders(keys)
	}
	res, err := r.DomainUsageBuckets.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &gen.DomainUsageBucketAggregate{
		Total:  &gen.DomainUsageBucketAggregateValues{Count: res.Total.Count, ResourceUsage: usageDecimal(usagebucketapi.UsageOf(res.Total))},
		Groups: make([]*gen.DomainUsageBucketAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		k := usagebucketapi.KeyOf(in.GroupBy, g.Keys)
		out.Groups = append(out.Groups, &gen.DomainUsageBucketAggregateGroup{
			Key:           &gen.DomainUsageBucketGroupKey{PeriodStart: k.PeriodStart, SlotName: k.SlotName, DomainID: k.Target},
			Count:         g.Values.Count,
			ResourceUsage: usageDecimal(usagebucketapi.UsageOf(g.Values)),
		})
	}
	return out, nil
}
