package domainstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// AdminSearch searches the domains of the whole table (superadmin). A filter with no
// state condition, nested ones included, returns the ready domains only.
// It reads from the standby when the standby replayed the write positions of the request
// (BEP-1094). A read records no audit entry.
func (s *Store) AdminSearch(ctx context.Context, in domain.SearchInput) (query.Result[domain.Domain], error) {
	op := domain.SearchOperation()
	return operate.ReadGlobal(ctx, s.env, operate.GlobalReadCall[query.Result[domain.Domain]]{
		Op:   op,
		Read: postgres.ReadStandby,
		Body: func(ctx context.Context, tx pgx.Tx) (query.Result[domain.Domain], error) {
			order, err := search.Resolve(s.spec, s.orders, in.Order)
			if err != nil {
				return query.Result[domain.Domain]{}, err
			}
			return s.searcher.Admin(ctx, tx, search.Query{Where: s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip})
		},
	})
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
