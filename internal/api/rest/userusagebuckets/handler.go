package userusagebucketsrest

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/userusagebuckets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/usagebucketapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

const kind = usagebucket.KindUser

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops usagebucketapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops usagebucketapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchUserUsageBuckets reads one page of the buckets of every resource group.
func (h *Handler) AdminSearchUserUsageBuckets(ctx context.Context, req gen.AdminSearchUserUsageBucketsRequestObject) (gen.AdminSearchUserUsageBucketsResponseObject, error) {
	var in usagebucket.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.Order, err = searchOrders(b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchUserUsageBuckets200JSONResponse(page(res)), nil
}

// ScopedSearchUserUsageBuckets reads one page of the buckets of the resource groups named.
func (h *Handler) ScopedSearchUserUsageBuckets(ctx context.Context, req gen.ScopedSearchUserUsageBucketsRequestObject) (gen.ScopedSearchUserUsageBucketsResponseObject, error) {
	b := req.Body
	page_, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := usagebucket.SearchInput{Page: page_}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if in.Order, err = searchOrders(b.OrderBy); err != nil {
		return nil, err
	}
	scopes := make([]entity.ResourceGroupID, len(b.Scope.ResourceGroupIds))
	for i, id := range b.Scope.ResourceGroupIds {
		scopes[i] = entity.NewID[entity.ResourceGroupKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchUserUsageBuckets200JSONResponse(page(res)), nil
}

// AdminAggregateUserUsageBuckets counts the buckets and sums their usage, in total and for each group.
func (h *Handler) AdminAggregateUserUsageBuckets(ctx context.Context, req gen.AdminAggregateUserUsageBucketsRequestObject) (gen.AdminAggregateUserUsageBucketsResponseObject, error) {
	var in usagebucket.AggregateInput
	var err error
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, err = groupBy(b.GroupBy); err != nil {
			return nil, err
		}
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateUserUsageBuckets200JSONResponse(aggregate(in.GroupBy, res)), nil
}

func searchOrders(keys *[]gen.UserUsageBucketOrderBy) ([]query.Order[usagebucket.OrderField], error) {
	if keys == nil {
		return nil, nil
	}
	pairs := make([][2]*query.Direction, len(*keys))
	for i, k := range *keys {
		for j, d := range []*gen.OrderDirection{k.PeriodStart, k.CreatedAt} {
			dir, err := direction(d)
			if err != nil {
				return nil, err
			}
			pairs[i][j] = dir
		}
	}
	return usagebucketapi.SearchOrders(pairs), nil
}

func direction(d *gen.OrderDirection) (*query.Direction, error) {
	if d == nil {
		return nil, nil
	}
	out, err := restfilter.Direction(func(msg string) error { return usagebucketapi.InvalidFilter(kind, msg) }, *d)
	return &out, err
}

func aggregateOrders(keys []gen.UserUsageBucketAggregateOrderBy) ([]query.Order[usagebucket.AggregatePart], error) {
	out := make([]usagebucketapi.AggregateOrder, len(keys))
	for i, k := range keys {
		for _, e := range []struct {
			dir *gen.OrderDirection
			to  **query.Direction
		}{
			{k.PeriodStart, &out[i].PeriodStart}, {k.SlotName, &out[i].SlotName}, {k.UserId, &out[i].Target},
			{k.Count, &out[i].Count}, {k.ResourceUsageSum, &out[i].UsageSum},
			{k.ResourceUsageMin, &out[i].UsageMin}, {k.ResourceUsageMax, &out[i].UsageMax},
		} {
			d, err := direction(e.dir)
			if err != nil {
				return nil, err
			}
			*e.to = d
		}
	}
	return usagebucketapi.Orders(out), nil
}

// groupBy returns the group fields of a request. The slot name groups by a string.
func groupBy(g *gen.UserUsageBucketGroupBy) ([]usagebucket.Group, error) {
	if g == nil {
		return nil, nil
	}
	var in usagebucketapi.GroupBy
	if p := g.PeriodStart; p != nil {
		in.PeriodStart = &usagebucketapi.PeriodStartGroup{Interval: string(p.Interval), Timezone: p.Timezone}
	}
	if s := g.SlotName; s != nil {
		if s.String == nil {
			return nil, usagebucketapi.InvalidFilter(kind, "the slot name groups by a string")
		}
		in.SlotName = &usagebucketapi.GroupFlag{IncludeNull: s.String.IncludeNull}
	}
	if t := g.UserId; t != nil {
		in.Target = &usagebucketapi.GroupFlag{IncludeNull: t.IncludeNull}
	}
	return in.Groups(kind)
}

func aggregate(groups []usagebucket.Group, res query.AggregateResult) gen.UserUsageBucketAggregate {
	total := usagebucketapi.UsageOf(res.Total)
	out := gen.UserUsageBucketAggregate{
		Total:  gen.UserUsageBucketAggregateValues{Count: res.Total.Count, ResourceUsage: decimal(total)},
		Groups: make([]gen.UserUsageBucketAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.UserUsageBucketAggregateGroup{
			Key: groupKey(usagebucketapi.KeyOf(groups, g.Keys)), Count: g.Values.Count, ResourceUsage: decimal(usagebucketapi.UsageOf(g.Values)),
		})
	}
	return out
}

func decimal(u usagebucketapi.Usage) gen.AggregateDecimal {
	return gen.AggregateDecimal{Count: u.Count, Sum: u.Sum, Min: u.Min, Max: u.Max}
}

// groupKey puts the keys of a group on the fields of the request. A field not in the request is
// left out of the response, and a field with no value is null.
func groupKey(k usagebucketapi.Key) gen.UserUsageBucketGroupKey {
	var out gen.UserUsageBucketGroupKey
	if k.Has[0] {
		out.PeriodStart = value(k.PeriodStart, func(t time.Time) string { return t.UTC().Format(time.RFC3339) })
	}
	if k.Has[1] {
		out.SlotName = value(k.SlotName, func(s string) string { return s })
	}
	if k.Has[2] {
		out.UserId = value(k.Target, func(id openapi_types.UUID) string { return id.String() })
	}
	return out
}

func value[T any](v *T, text func(T) string) patch.Value[string] {
	if v == nil {
		return patch.Null[string]()
	}
	return patch.Set(text(*v))
}

func page(res query.Result[usagebucket.Bucket]) gen.UserUsageBucketPage {
	out := gen.UserUsageBucketPage{Items: make([]gen.UserUsageBucket, len(res.Items)), TotalCount: res.Total}
	for i, b := range res.Items {
		out.Items[i] = bucket(b)
	}
	return out
}

func bucket(b usagebucket.Bucket) gen.UserUsageBucket {
	return gen.UserUsageBucket{
		Id:                 b.ID,
		ResourceGroupId:    b.ResourceGroupID.UUID(),
		DomainId:           b.DomainID.UUID(),
		ProjectId:          b.ProjectID.UUID(),
		UserId:             b.UserID.UUID(),
		PeriodStart:        openapi_types.Date{Time: b.PeriodStart},
		PeriodEnd:          openapi_types.Date{Time: b.PeriodEnd},
		ResourceUsage:      quantities(b.ResourceUsage()),
		CapacitySnapshot:   quantities(b.CapacitySnapshot()),
		AverageDailyUsage:  quantities(b.AverageDailyUsage()),
		UsageCapacityRatio: quantities(b.UsageCapacityRatio()),
		CreatedAt:          b.CreatedAt,
		UpdatedAt:          b.UpdatedAt,
	}
}

func quantities(qs []usagebucket.Quantity) []gen.ResourceSlotQuantity {
	out := make([]gen.ResourceSlotQuantity, len(qs))
	for i, q := range qs {
		out[i] = gen.ResourceSlotQuantity{SlotName: q.SlotName, Quantity: q.Quantity}
	}
	return out
}

// filterFields are the fields the admin and the scoped filter of the tag share.
type filterFields struct {
	Id, ResourceGroupId, DomainId, ProjectId, UserId *gen.UUIDFilter
	PeriodStart, PeriodEnd                           *gen.DateFilter
}

func (f filterFields) filter() usagebucket.Filter {
	uuid := func(v *gen.UUIDFilter) *query.UUIDFilter { return restfilter.UUID((*restfilter.UUIDInput)(v)) }
	return usagebucket.Filter{
		ID: uuid(f.Id), ResourceGroupID: uuid(f.ResourceGroupId), DomainID: uuid(f.DomainId),
		ProjectID:   uuid(f.ProjectId),
		UserID:      uuid(f.UserId),
		PeriodStart: date(f.PeriodStart), PeriodEnd: date(f.PeriodEnd),
	}
}

func date(f *gen.DateFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	day := func(d *openapi_types.Date) *time.Time {
		if d == nil {
			return nil
		}
		return &d.Time
	}
	return usagebucketapi.DateFilter(day(f.Before), day(f.After), day(f.Equals), day(f.NotEquals))
}

func globalFilter(f gen.AdminUserUsageBucketFilter) (usagebucket.Filter, error) {
	out := filterFields{Id: f.Id, ResourceGroupId: f.ResourceGroupId, DomainId: f.DomainId, ProjectId: f.ProjectId, UserId: f.UserId, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	var err error
	if out.And, err = nested(f.AND, globalFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, globalFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, globalFilter)
	return out, err
}

func scopedFilter(f gen.ScopedUserUsageBucketFilter) (usagebucket.Filter, error) {
	out := filterFields{Id: f.Id, ResourceGroupId: f.ResourceGroupId, DomainId: f.DomainId, ProjectId: f.ProjectId, UserId: f.UserId, PeriodStart: f.PeriodStart, PeriodEnd: f.PeriodEnd}.filter()
	var err error
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

// nested converts the list of a nested filter; a nil list is nil.
func nested[F any](list *[]F, convert func(F) (usagebucket.Filter, error)) ([]usagebucket.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]usagebucket.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
