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

const userUsageBucketTypeName = "UserUsageBucket"

// userUsageBucketResolvers is the part of the Resolver the UserUsageBucket resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type userUsageBucketResolvers struct {
	// UserUsageBuckets runs the operations of the UserUsageBucket.
	UserUsageBuckets usagebucketapi.Ops
}

// UseUserUsageBuckets sets the operations of the UserUsageBucket.
func (r *Resolver) UseUserUsageBuckets(ops usagebucketapi.Ops) { r.UserUsageBuckets = ops }

func (*userUsageBucketResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[userUsageBucketTypeName] = dataloadgen.NewLoader(r.userUsageBucketNodes, opts...)
}

// userUsageBucketNodes is the batch function of the UserUsageBucket node loader: one read of the
// buckets of the keys under the READ of the resource group of each.
func (r *Resolver) userUsageBucketNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return usageBucketNodes(ctx, r.UserUsageBuckets, keys, userUsageBucketNode)
}

func userUsageBucketNode(b usagebucket.Bucket) *gen.UserUsageBucket {
	return &gen.UserUsageBucket{
		ID:                 compat.EncodeRelayID(userUsageBucketTypeName, b.ID),
		FieldID:            b.ID,
		ResourceGroupID:    b.ResourceGroupID.UUID(),
		DomainID:           b.DomainID.UUID(),
		ProjectID:          b.ProjectID.UUID(),
		UserID:             b.UserID.UUID(),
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

func userUsageBucketPage(res query.Result[usagebucket.Bucket]) *gen.UserUsageBucketPage {
	out := &gen.UserUsageBucketPage{Items: make([]*gen.UserUsageBucket, 0, len(res.Items)), TotalCount: res.Total}
	for _, b := range res.Items {
		out.Items = append(out.Items, userUsageBucketNode(b))
	}
	return out
}

// searchUserUsageBuckets reads one page of the buckets of the resource groups named, or of every
// resource group when scopes is nil.
func (r *Resolver) searchUserUsageBuckets(ctx context.Context, scopes []entity.ResourceGroupID, f usagebucket.Filter, orderBy []*gen.UserUsageBucketOrderBy, limit, offset *int) (*gen.UserUsageBucketPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := usagebucket.SearchInput{Filter: f, Page: page, Skip: pageSkip(ctx)}
	in.Order = usageSearchOrders(orderBy, func(o gen.UserUsageBucketOrderBy) [2]*gen.OrderDirection {
		return [2]*gen.OrderDirection{o.PeriodStart, o.CreatedAt}
	})
	var res query.Result[usagebucket.Bucket]
	if scopes == nil {
		res, err = r.UserUsageBuckets.GlobalSearch(ctx, in)
	} else {
		res, err = r.UserUsageBuckets.ScopedSearch(ctx, scopes, in)
	}
	if err != nil {
		return nil, err
	}
	return userUsageBucketPage(res), nil
}

// resourceGroupUserUsageBuckets is the list of the buckets under a resource group: the search of
// the resource group as the only scope.
func (r *Resolver) resourceGroupUserUsageBuckets(ctx context.Context, id uuid.UUID, filter *gen.UserUsageBucketFilter, orderBy []*gen.UserUsageBucketOrderBy, limit, offset *int) (*gen.UserUsageBucketPage, error) {
	var f usagebucket.Filter
	if filter != nil {
		var err error
		if f, err = userUsageBucketFilter(*filter); err != nil {
			return nil, err
		}
	}
	return r.searchUserUsageBuckets(ctx, usageScopes([]uuid.UUID{id}), f, orderBy, limit, offset)
}

func adminUserUsageBucketFilter(f gen.AdminUserUsageBucketFilter) (usagebucket.Filter, error) {
	out, err := usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, UserID: f.UserID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedUserUsageBucketFilters(f.And, adminUserUsageBucketFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedUserUsageBucketFilters(f.Or, adminUserUsageBucketFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedUserUsageBucketFilters(f.Not, adminUserUsageBucketFilter)
	return out, err
}

func scopedUserUsageBucketFilter(f gen.ScopedUserUsageBucketFilter) (usagebucket.Filter, error) {
	out, err := usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, UserID: f.UserID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nestedUserUsageBucketFilters(f.And, scopedUserUsageBucketFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedUserUsageBucketFilters(f.Or, scopedUserUsageBucketFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedUserUsageBucketFilters(f.Not, scopedUserUsageBucketFilter)
	return out, err
}

func userUsageBucketFilter(f gen.UserUsageBucketFilter) (usagebucket.Filter, error) {
	return usageFilterFields{FieldID: f.FieldID, ResourceGroupID: f.ResourceGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, UserID: f.UserID, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
}

func nestedUserUsageBucketFilters[F any](list []*F, convert func(F) (usagebucket.Filter, error)) ([]usagebucket.Filter, error) {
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

// aggregateUserUsageBuckets counts the buckets and sums their usage, in total and for each group.
func (r *Resolver) aggregateUserUsageBuckets(ctx context.Context, f usagebucket.Filter, groupBy *gen.UserUsageBucketGroupBy, orderBy []*gen.UserUsageBucketAggregateOrderBy, limit *int) (*gen.UserUsageBucketAggregate, error) {
	in := usagebucket.AggregateInput{Filter: f, Limit: limit}
	var err error
	if groupBy != nil {
		if in.GroupBy, err = usageGroupBy(usagebucket.KindUser, groupBy.PeriodStart, groupBy.SlotName, groupBy.UserID); err != nil {
			return nil, err
		}
	}
	if orderBy != nil {
		keys := make([]usagebucketapi.AggregateOrder, len(orderBy))
		for i, o := range orderBy {
			keys[i] = usagebucketapi.AggregateOrder{
				PeriodStart: usageDirection(o.PeriodStart), SlotName: usageDirection(o.SlotName), Target: usageDirection(o.UserID),
				Count: usageDirection(o.Count), UsageSum: usageDirection(o.ResourceUsageSum),
				UsageMin: usageDirection(o.ResourceUsageMin), UsageMax: usageDirection(o.ResourceUsageMax),
			}
		}
		in.Order = usagebucketapi.Orders(keys)
	}
	res, err := r.UserUsageBuckets.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &gen.UserUsageBucketAggregate{
		Total:  &gen.UserUsageBucketAggregateValues{Count: res.Total.Count, ResourceUsage: usageDecimal(usagebucketapi.UsageOf(res.Total))},
		Groups: make([]*gen.UserUsageBucketAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		k := usagebucketapi.KeyOf(in.GroupBy, g.Keys)
		out.Groups = append(out.Groups, &gen.UserUsageBucketAggregateGroup{
			Key:           &gen.UserUsageBucketGroupKey{PeriodStart: k.PeriodStart, SlotName: k.SlotName, UserID: k.Target},
			Count:         g.Values.Count,
			ResourceUsage: usageDecimal(usagebucketapi.UsageOf(g.Values)),
		})
	}
	return out, nil
}
