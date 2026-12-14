package domainstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the domains of the whole table (superadmin). A filter with no
// state condition, nested ones included, returns the ready domains only.
// It reads from the standby when the standby replayed the write positions of the request
// (BEP-1094). A read records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in domain.SearchInput) (query.Result[domain.Domain], error) {
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in})
}

// searchRead is the read of GlobalSearch.
type searchRead struct {
	s  *Store
	in domain.SearchInput
}

func (searchRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: domain.SearchOperation()}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[domain.Domain], error) {
	s, in := r.s, r.in
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return query.Result[domain.Domain]{}, err
	}
	return s.searcher.Global(ctx, tx, search.Query{Where: s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip})
}

// withDefaultState adds the condition state = ready to a filter that names no state, in
// the filter or in a filter nested in it.
func (s *Store) withDefaultState(f domain.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.DomainsState, string(lifecycle.StateReady)))
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL
// (nullable) matches a not condition on its NULL rows too, as NULL is not any value.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	eq := func(v T) search.Cond { return search.Eq(col, string(v)) }
	anyOf := func(vs []T) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.Or(search.IsNull(col), search.Not(c))
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		// A filter with no operator is rejected, as an empty string filter is.
		return search.Or()
	}
	return search.And(cs...)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f domain.Filter) search.Cond {
	var cs []search.Cond
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DomainsName, *f.Name))
	}
	if f.Description != nil {
		cs = append(cs, search.Match(schema.DomainsDescription, *f.Description))
	}
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.DomainsID, *f.EntityID))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.DomainsState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.DomainsDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DomainsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DomainsUpdatedAt, *f.UpdatedAt))
	}
	if f.ContainerRegistries != nil {
		cs = append(cs, registryRelationCond(*f.ContainerRegistries))
	}
	if f.And != nil {
		cs = append(cs, search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func (s *Store) filterConds(fs []domain.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

// GlobalAggregate computes the values of the domains of the whole table, in total and for each
// group (a superadmin or a monitor, the gate of GlobalSearch). The filter is that of GlobalSearch,
// the default ready state included, so the count of the total is the total of a search with
// the same filter. One statement reads the total and the groups.
func (s *Store) GlobalAggregate(ctx context.Context, in domain.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.env, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in domain.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: domain.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	s, in := r.s, r.in
	groups, err := aggregateGroups(in.GroupBy)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where:  s.withDefaultState(in.Filter),
		Groups: groups,
		Measures: []search.Measure{
			domain.MeasureCreatedAt: search.TimeMeasure(schema.DomainsCreatedAt),
			domain.MeasureUpdatedAt: search.TimeMeasure(schema.DomainsUpdatedAt),
			domain.MeasureIsDefault: search.BoolMeasure(schema.DomainsIsDefault),
		},
		Order: order,
		Limit: in.Limit,
	})
}

// aggregateGroups maps the group fields of a request to the columns. A time field needs an
// interval and a time zone, and an enum field takes neither.
func aggregateGroups(in []query.Group[domain.GroupField]) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Field.IsTime() != (g.Interval != nil) || g.Field.IsTime() != (g.Timezone != nil) {
			return nil, errcode.NewEntity(domain.Type(), errcode.Search, errcode.InvalidInput).
				WithMsg("a time group takes an interval and a time zone, and any other group takes neither")
		}
		switch g.Field {
		case domain.GroupState:
			out[i] = search.TextGroup(schema.DomainsState)
		case domain.GroupDesiredState:
			out[i] = search.TextGroup(schema.DomainsDesiredState)
		case domain.GroupCreatedAt:
			out[i] = search.TimeGroup(schema.DomainsCreatedAt, *g.Interval, *g.Timezone)
		case domain.GroupUpdatedAt:
			out[i] = search.TimeGroup(schema.DomainsUpdatedAt, *g.Interval, *g.Timezone)
		default:
			return nil, errcode.NewEntity(domain.Type(), errcode.Search, errcode.InvalidInput).WithMsg("unknown group field")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key part
// needs its field in the group list.
func aggregateOrder(in domain.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	keyIndex := func(f domain.GroupField) (int, error) {
		for i, g := range in.GroupBy {
			if g.Field == f {
				return i, nil
			}
		}
		return 0, errcode.NewEntity(domain.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("an order by a group key needs the field in groupBy")
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		var err error
		switch o.Field {
		case domain.PartState:
			ao.By = query.ByKey
			ao.Index, err = keyIndex(domain.GroupState)
		case domain.PartDesiredState:
			ao.By = query.ByKey
			ao.Index, err = keyIndex(domain.GroupDesiredState)
		case domain.PartCreatedAt:
			ao.By = query.ByKey
			ao.Index, err = keyIndex(domain.GroupCreatedAt)
		case domain.PartUpdatedAt:
			ao.By = query.ByKey
			ao.Index, err = keyIndex(domain.GroupUpdatedAt)
		case domain.PartCount:
			ao.By = query.ByCount
		case domain.PartCreatedAtMin:
			ao.By, ao.Index = query.ByMin, domain.MeasureCreatedAt
		case domain.PartCreatedAtMax:
			ao.By, ao.Index = query.ByMax, domain.MeasureCreatedAt
		case domain.PartUpdatedAtMin:
			ao.By, ao.Index = query.ByMin, domain.MeasureUpdatedAt
		case domain.PartUpdatedAtMax:
			ao.By, ao.Index = query.ByMax, domain.MeasureUpdatedAt
		case domain.PartIsDefaultTrueCount:
			ao.By, ao.Index = query.ByTrueCount, domain.MeasureIsDefault
		case domain.PartIsDefaultFalseCount:
			ao.By, ao.Index = query.ByFalseCount, domain.MeasureIsDefault
		default:
			err = errcode.NewEntity(domain.Type(), errcode.Search, errcode.InvalidInput).WithMsg("unknown order part")
		}
		if err != nil {
			return nil, err
		}
		out[i] = ao
	}
	return out, nil
}
