package fairsharestore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// uuidCond is the condition of a filter on an id: the operators that are set apply together.
type uuidCond func(ctx context.Context, tx pgx.Tx, f *query.UUIDFilter) (search.Cond, error)

// condKit names, for one kind, the conditions a fair share filter reads. A nil uuidCond is an
// id the kind has not: a filter that sets it is invalid input.
type condKit struct {
	resourceGroup, domain, project, user uuidCond
	factor                               schema.Col[pgtype.Numeric]
	lastCalculated                       schema.Col[time.Time]
}

// idCond is the uuidCond of an id column.
func idCond[T search.TypedID](c schema.Col[T], mk func(uuid.UUID) T) uuidCond {
	return func(_ context.Context, _ pgx.Tx, f *query.UUIDFilter) (search.Cond, error) {
		return idOps(f, func(ids []uuid.UUID) search.Cond { return search.In(c, mapIDs(ids, mk)) }), nil
	}
}

// idOps applies the operators of a uuid filter. in matches the rows that hold one of the ids.
// A filter with no operator is invalid input.
func idOps(f *query.UUIDFilter, in func([]uuid.UUID) search.Cond) search.Cond {
	if f.Equals == nil && f.NotEquals == nil && f.In == nil && f.NotIn == nil {
		return search.Invalid("a uuid filter has no operator")
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, in([]uuid.UUID{*f.Equals}))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(in([]uuid.UUID{*f.NotEquals})))
	}
	if f.In != nil {
		cs = append(cs, in(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(in(f.NotIn)))
	}
	return search.And(cs...)
}

func mapIDs[T any](ids []uuid.UUID, mk func(uuid.UUID) T) []T {
	out := make([]T, len(ids))
	for i, id := range ids {
		out[i] = mk(id)
	}
	return out
}

// cond turns the filter into a condition, as fairshare.Select applies it to the targets: the
// conditions that are set apply together, and a filter with no condition is invalid input.
func (k condKit) cond(ctx context.Context, tx pgx.Tx, f fairshare.Filter) (search.Cond, error) {
	if f.IsZero() {
		return search.Invalid("a filter has no condition"), nil
	}
	var cs []search.Cond
	for _, c := range []struct {
		f    *query.UUIDFilter
		make uuidCond
	}{{f.ResourceGroupID, k.resourceGroup}, {f.DomainID, k.domain}, {f.ProjectID, k.project}, {f.UserID, k.user}} {
		if c.f == nil {
			continue
		}
		if c.make == nil {
			return search.Invalid("the filter names an id this fair share has not"), nil
		}
		cond, err := c.make(ctx, tx, c.f)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, cond)
	}
	if f.FairShareFactor != nil {
		cs = append(cs, search.Numeric(k.factor, *f.FairShareFactor))
	}
	if f.LastCalculatedAt != nil {
		// A NULL time matches no operator, also under a Not.
		cs = append(cs, search.And(search.Not(search.IsNull(k.lastCalculated)), search.Time(k.lastCalculated, *f.LastCalculatedAt)))
	}
	and, err := k.nested(ctx, tx, f.And)
	if err != nil {
		return search.Cond{}, err
	}
	cs = append(cs, and...)
	if len(f.Or) > 0 {
		or, err := k.nested(ctx, tx, f.Or)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.Or(or...))
	}
	if len(f.Not) > 0 {
		not, err := k.nested(ctx, tx, f.Not)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.Not(search.Or(not...)))
	}
	return search.And(cs...), nil
}

func (k condKit) nested(ctx context.Context, tx pgx.Tx, list []fairshare.Filter) ([]search.Cond, error) {
	out := make([]search.Cond, len(list))
	for i, g := range list {
		c, err := k.cond(ctx, tx, g)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// where is the condition of a search: none for a filter that sets nothing.
func (k condKit) where(ctx context.Context, tx pgx.Tx, f fairshare.Filter) (search.Cond, error) {
	if f.IsZero() {
		return search.Cond{}, nil
	}
	return k.cond(ctx, tx, f)
}

// narrow is the ids a top-level condition on an id limits a scoped search to: the value of
// equals, else the values of in. A filter that does not limit gives nil, and an empty in
// gives an id no row has.
func narrow(f *query.UUIDFilter) []uuid.UUID {
	switch {
	case f == nil:
		return nil
	case f.Equals != nil:
		return []uuid.UUID{*f.Equals}
	case f.In != nil && len(f.In) == 0:
		return []uuid.UUID{uuid.Nil}
	default:
		return f.In
	}
}

func uuids[T search.TypedID](ids []T) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// resourceGroupCond is the uuidCond of the resource group column of a table.
func resourceGroupCond(c schema.Col[entity.ResourceGroupID]) uuidCond {
	return idCond(c, entity.NewID[entity.ResourceGroupKind])
}
