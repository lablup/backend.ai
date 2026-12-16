package resourceallocationstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/resourceallocation/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Aggregate sums the quantities of every resource allocation, in total and for each group. The
// caller needs the global READ of the sessions.
func (s *Store) Aggregate(ctx context.Context, in resourceallocation.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.env, aggregateRead{s: s, in: in,
		req: rbac.GlobalRequirement{Op: resourceallocation.AggregateOperation()}})
}

// ScopedAggregates answers the aggregate for each scope, in request order. A scope the caller
// may not read, or that does not exist, has the reason in Err and the others are still answered.
func (s *Store) ScopedAggregates(ctx context.Context, in resourceallocation.ScopedAggregateInput) ([]resourceallocation.ScopedAggregate, error) {
	if len(in.Scopes) == 0 || len(in.Scopes) > resourceallocation.MaxScopes {
		return nil, resourceallocation.Invalid(errcode.Search, "a scoped aggregate names 1 to 100 scopes")
	}
	for _, sc := range in.Scopes {
		if err := sc.Validate(); err != nil {
			return nil, err
		}
	}
	out := make([]resourceallocation.ScopedAggregate, len(in.Scopes))
	for i, sc := range in.Scopes {
		out[i].Scope = sc
		res, err := pipeline.Read(ctx, s.env, s.scopedRead(sc, in.AggregateInput))
		if err != nil {
			out[i].Err = err
			continue
		}
		out[i].Result = res
	}
	return out, nil
}

type aggregateRead struct {
	s     *Store
	in    resourceallocation.AggregateInput
	req   rbac.Requirement
	extra func(context.Context, pgx.Tx) (search.Cond, error)
}

func (r aggregateRead) Requirement() rbac.Requirement { return r.req }

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	var extra search.Cond
	if r.extra != nil {
		c, err := r.extra(ctx, tx)
		if err != nil {
			return query.AggregateResult{}, err
		}
		extra = c
	}
	return r.s.aggregate(ctx, tx, r.in, extra)
}

// scopedRead is the aggregate of one scope: the gate of the scope and the rows of its kernels.
func (s *Store) scopedRead(sc resourceallocation.AggregateScope, in resourceallocation.AggregateInput) aggregateRead {
	r := aggregateRead{s: s, in: in}
	groups := groupIDsOf(in.Filter.ResourceGroupID)
	switch {
	case sc.Session != nil:
		id := *sc.Session
		r.req = rbac.FieldRequirement{
			Owners: []rbac.SingleRequirement{{Op: resourceallocation.ScopedAggregateSessionOperation(), ID: id.Runtime()}},
			Global: resourceallocation.AggregateOperation(),
		}
		r.extra = s.kernelsIn(sqlgen.KernelIDsInScopeParams{SessionIds: []uuid.UUID{id.UUID()}})
	case sc.User != nil:
		id := *sc.User
		r.req = scopeRequirement(id.Runtime())
		r.extra = s.kernelsIn(sqlgen.KernelIDsInScopeParams{UserIds: []uuid.UUID{id.UUID()}, GroupIds: groups})
	case sc.Project != nil:
		id := *sc.Project
		r.req = scopeRequirement(id.Runtime())
		r.extra = s.kernelsIn(sqlgen.KernelIDsInScopeParams{ProjectIds: []uuid.UUID{id.UUID()}, GroupIds: groups})
	default:
		id := *sc.Domain
		r.req = scopeRequirement(id.Runtime())
		r.extra = s.kernelsIn(sqlgen.KernelIDsInScopeParams{DomainIds: []uuid.UUID{id.UUID()}, GroupIds: groups})
	}
	return r
}

func scopeRequirement(scope entity.RuntimeID) rbac.Requirement {
	return rbac.ScopeRequirement{Op: resourceallocation.ScopedAggregateOperation(), Scopes: []entity.RuntimeID{scope}}
}

// groupIDsOf returns the resource groups a filter selects with equals or in, which the query
// of the kernels of a scope joins on. Any other operator leaves the groups to the filter.
func groupIDsOf(f *query.UUIDFilter) []uuid.UUID {
	switch {
	case f == nil:
		return nil
	case f.Equals != nil:
		return []uuid.UUID{*f.Equals}
	default:
		return f.In
	}
}

// aggregate runs the aggregate under the filter and the extra condition. The groups by slot
// name are by slot type id, and the keys are turned into names afterwards.
func (s *Store) aggregate(ctx context.Context, tx pgx.Tx, in resourceallocation.AggregateInput, extra search.Cond) (query.AggregateResult, error) {
	where, err := s.cond(ctx, tx, in.Filter)
	if err != nil {
		return query.AggregateResult{}, err
	}
	groups, err := groupsOf(in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	res, err := s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where: search.And(where, extra), Groups: groups, Order: order, Limit: in.Limit,
		Measures: []search.Measure{
			search.DecimalMeasure(schema.ResourceAllocationsRequested), search.DecimalMeasure(schema.ResourceAllocationsReserved),
			search.DecimalMeasure(schema.ResourceAllocationsUsed),
		},
	})
	if err != nil {
		return query.AggregateResult{}, err
	}
	return res, s.slotKeysToNames(ctx, tx, in.GroupBy, &res)
}

func groupsOf(in []query.Group[resourceallocation.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, resourceallocation.Invalid(errcode.Search, "a group takes no interval or time zone")
		}
		switch g.Field {
		case resourceallocation.GroupSlotName:
			out[i] = search.IDGroup(schema.ResourceAllocationsResourceSlotTypeID)
		default:
			return nil, resourceallocation.Invalid(errcode.Search, "unknown group field")
		}
	}
	return out, nil
}

func aggregateOrder(in resourceallocation.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		p := o.Field
		switch {
		case p.Count:
			ao.By = query.ByCount
		case p.Measure != nil:
			ao.By, ao.Index = p.By, int(*p.Measure)
		case p.Group != nil:
			idx := -1
			for j, g := range in.GroupBy {
				if g.Field == *p.Group {
					idx = j
				}
			}
			if idx < 0 {
				return nil, resourceallocation.Invalid(errcode.Search, "an order by a group key needs the field in groupBy")
			}
			ao.By, ao.Index = query.ByKey, idx
		default:
			return nil, resourceallocation.Invalid(errcode.Search, "an order part sets one field")
		}
		out[i] = ao
	}
	return out, nil
}

// slotKeysToNames turns the slot type id key of each group into the slot name.
func (s *Store) slotKeysToNames(ctx context.Context, tx pgx.Tx, by []query.Group[resourceallocation.GroupField], res *query.AggregateResult) error {
	idx := -1
	for i, g := range by {
		if g.Field == resourceallocation.GroupSlotName {
			idx = i
		}
	}
	if idx < 0 {
		return nil
	}
	var ids []uuid.UUID
	for _, g := range res.Groups {
		if k := g.Keys[idx]; k.UUID != nil {
			ids = append(ids, *k.UUID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.SlotNamesByID(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, resourceallocation.Type(), errcode.Search)
	}
	names := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		names[r.ID.UUID()] = r.SlotName
	}
	for i := range res.Groups {
		k := &res.Groups[i].Keys[idx]
		if k.UUID == nil {
			continue
		}
		name, ok := names[*k.UUID]
		if !ok {
			return errcode.NewEntity(resourceallocation.Type(), errcode.Search, errcode.Internal).WithMsg(fmt.Sprintf("slot type %s has no name", k.UUID))
		}
		k.Text, k.UUID = &name, nil
	}
	return nil
}
