package sshkeystore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterCond(f sshkey.Filter) (search.Cond, error) {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, valueCond(schema.SSHKeypairsID, uuidValues(*f.FieldID)))
	}
	if f.UserID != nil {
		cs = append(cs, valueCond(schema.SSHKeypairsUserID, userValues(*f.UserID)))
	}
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.SSHKeypairsIsDefault, *f.IsDefault))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.SSHKeypairsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.SSHKeypairsUpdatedAt, *f.UpdatedAt))
	}
	nested := []struct {
		list []sshkey.Filter
		join func(...search.Cond) search.Cond
	}{
		{f.And, search.And},
		{f.Or, search.Or},
		{f.Not, func(cs ...search.Cond) search.Cond { return search.Not(search.Or(cs...)) }},
	}
	for _, n := range nested {
		if len(n.list) == 0 {
			continue
		}
		conds := make([]search.Cond, len(n.list))
		for i, c := range n.list {
			var err error
			if conds[i], err = filterCond(c); err != nil {
				return search.Cond{}, err
			}
		}
		cs = append(cs, n.join(conds...))
	}
	return search.And(cs...), nil
}

// values are the operators of a filter on a column of type T.
type values[T comparable] struct {
	equals, notEquals *T
	in, notIn         []T
}

func uuidValues(f query.UUIDFilter) values[uuid.UUID] {
	return values[uuid.UUID]{equals: f.Equals, notEquals: f.NotEquals, in: f.In, notIn: f.NotIn}
}

func userValues(f query.UUIDFilter) values[entity.UserID] {
	var v values[entity.UserID]
	if f.Equals != nil {
		id := entity.NewID[entity.UserKind](*f.Equals)
		v.equals = &id
	}
	if f.NotEquals != nil {
		id := entity.NewID[entity.UserKind](*f.NotEquals)
		v.notEquals = &id
	}
	for _, id := range f.In {
		v.in = append(v.in, entity.NewID[entity.UserKind](id))
	}
	for _, id := range f.NotIn {
		v.notIn = append(v.notIn, entity.NewID[entity.UserKind](id))
	}
	return v
}

// valueCond turns the operators of v into a condition on col. The columns are not null, so a
// negation needs no NULL case.
func valueCond[T comparable](col schema.Col[T], v values[T]) search.Cond {
	var cs []search.Cond
	if v.equals != nil {
		cs = append(cs, search.Eq(col, *v.equals))
	}
	if v.notEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, *v.notEquals)))
	}
	if v.in != nil {
		cs = append(cs, search.Or(eqs(col, v.in)...))
	}
	if v.notIn != nil {
		cs = append(cs, search.Not(search.Or(eqs(col, v.notIn)...)))
	}
	return search.And(cs...)
}

func eqs[T comparable](col schema.Col[T], vs []T) []search.Cond {
	out := make([]search.Cond, len(vs))
	for i, v := range vs {
		out[i] = search.Eq(col, v)
	}
	return out
}
