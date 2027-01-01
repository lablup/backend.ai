package chatconnectionstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func (s *Store) searchQuery(in chatconnection.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterSpec().Cond(in.Filter), Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

func filterSpec() search.FilterSpec[chatconnection.Filter] {
	return search.FilterSpec[chatconnection.Filter]{
		Fields: []search.Field[chatconnection.Filter]{
			idField,
			search.StringField(schema.ChatConnectionsName, func(f chatconnection.Filter) *query.StringFilter { return f.Name }),
			search.TimeField(schema.ChatConnectionsCreatedAt, func(f chatconnection.Filter) *query.TimeFilter { return f.CreatedAt }),
			search.TimeField(schema.ChatConnectionsUpdatedAt, func(f chatconnection.Filter) *query.TimeFilter { return f.UpdatedAt }),
		},
		Nested: func(f chatconnection.Filter) search.Nested[chatconnection.Filter] {
			return search.Nested[chatconnection.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// idField is the filter of the id, a column of a plain UUID. The column is not null, so a
// negation needs no NULL case.
func idField(f chatconnection.Filter) search.Cond {
	v := f.FieldID
	if v == nil {
		return search.Cond{}
	}
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = search.Eq(schema.ChatConnectionsID, id)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if v.Equals != nil {
		cs = append(cs, search.Eq(schema.ChatConnectionsID, *v.Equals))
	}
	if v.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(schema.ChatConnectionsID, *v.NotEquals)))
	}
	if v.In != nil {
		cs = append(cs, anyOf(v.In))
	}
	if v.NotIn != nil {
		cs = append(cs, search.Not(anyOf(v.NotIn)))
	}
	return search.And(cs...)
}
