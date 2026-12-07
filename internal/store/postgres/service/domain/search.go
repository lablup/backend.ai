package domainstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// AdminSearch searches the domains of the whole table (superadmin). It adds no condition
// of its own: a deleted domain is in the result unless the filter names the state.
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
			return s.searcher.Admin(ctx, tx, search.Query{Where: s.filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns()})
		},
	})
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
		cs = append(cs, idCond(*f.EntityID))
	}
	if f.State != nil {
		states := make([]search.Cond, len(f.State))
		for i, st := range f.State {
			states[i] = search.Eq(schema.DomainsState, string(st))
		}
		cs = append(cs, search.Or(states...))
	}
	if f.DesiredState != nil {
		states := make([]search.Cond, len(f.DesiredState))
		for i, st := range f.DesiredState {
			states[i] = search.Eq(schema.DomainsDesiredState, string(st))
		}
		cs = append(cs, search.Or(states...))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DomainsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DomainsUpdatedAt, *f.UpdatedAt))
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

// idCond turns a UUID filter on the id column into a condition.
func idCond(f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(schema.DomainsID, entity.NewID[entity.DomainKind](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(schema.DomainsID, entity.NewID[entity.DomainKind](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(idConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(idConds(f.NotIn)...)))
	}
	return search.And(cs...)
}

func idConds(ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(schema.DomainsID, entity.NewID[entity.DomainKind](id))
	}
	return out
}
