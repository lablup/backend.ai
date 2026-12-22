package entitysharestore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterCond(f entityshare.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, valueCond(schema.EntitySharesID, uuidValues(*f.EntityID, entity.NewID[entity.EntityShareKind]), notNull))
	}
	if f.TargetType != nil {
		cs = append(cs, search.Match(schema.EntitySharesTargetEntityType, *f.TargetType))
	}
	if f.TargetID != nil {
		cs = append(cs, valueCond(schema.EntitySharesTargetEntityID, uuidValues(*f.TargetID, uuidOf), notNull))
	}
	if f.SharerUserID != nil {
		cs = append(cs, valueCond(schema.EntitySharesSharerUserID, uuidValues(*f.SharerUserID, entity.NewID[entity.UserKind]), nullable))
	}
	if f.RecipientType != nil {
		cs = append(cs, search.MatchNullable(schema.EntitySharesRecipientEntityType, *f.RecipientType))
	}
	if f.RecipientID != nil {
		cs = append(cs, valueCond(schema.EntitySharesRecipientEntityID, uuidValues(*f.RecipientID, uuidOf), nullable))
	}
	if f.RecipientEmail != nil {
		cs = append(cs, search.MatchNullable(schema.EntitySharesRecipientEmail, *f.RecipientEmail))
	}
	if f.Status != nil {
		cs = append(cs, valueCond(schema.EntitySharesStatus, enumValues(*f.Status), notNull))
	}
	if f.ExpiresAt != nil {
		cs = append(cs, search.TimeNullable(schema.EntitySharesExpiresAt, *f.ExpiresAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.EntitySharesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.EntitySharesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(entityshare.Type(), *f.Labels))
	}
	nested := []struct {
		list []entityshare.Filter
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
			conds[i] = filterCond(c)
		}
		cs = append(cs, n.join(conds...))
	}
	return search.And(cs...)
}

func uuidOf(id uuid.UUID) uuid.UUID { return id }

// columnNull tells whether a column may be NULL: a negation on it matches the NULL rows.
type columnNull bool

const (
	notNull  columnNull = false
	nullable columnNull = true
)

// values are the operators of a filter on a column of type T.
type values[T comparable] struct {
	equals, notEquals *T
	in, notIn         []T
}

// uuidValues converts the operators of a UUID filter with mk, which makes the typed value.
func uuidValues[T comparable](f query.UUIDFilter, mk func(uuid.UUID) T) values[T] {
	var v values[T]
	one := func(id *uuid.UUID) *T {
		if id == nil {
			return nil
		}
		t := mk(*id)
		return &t
	}
	many := func(ids []uuid.UUID) []T {
		var out []T
		for _, id := range ids {
			out = append(out, mk(id))
		}
		return out
	}
	v.equals, v.notEquals = one(f.Equals), one(f.NotEquals)
	v.in, v.notIn = many(f.In), many(f.NotIn)
	return v
}

func enumValues[T ~string](f query.EnumFilter[T]) values[string] {
	var v values[string]
	one := func(e *T) *string {
		if e == nil {
			return nil
		}
		s := string(*e)
		return &s
	}
	many := func(es []T) []string {
		var out []string
		for _, e := range es {
			out = append(out, string(e))
		}
		return out
	}
	v.equals, v.notEquals = one(f.Equals), one(f.NotEquals)
	v.in, v.notIn = many(f.In), many(f.NotIn)
	return v
}

// valueCond turns the operators of v into a condition on col. An operator that is set with no
// value is an invalid condition, as an empty filter is. A negation on a nullable column
// matches the NULL rows.
func valueCond[T comparable](col schema.Col[T], v values[T], null columnNull) search.Cond {
	not := func(c search.Cond) search.Cond {
		if null == nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if v.equals != nil {
		cs = append(cs, search.Eq(col, *v.equals))
	}
	if v.notEquals != nil {
		cs = append(cs, not(search.Eq(col, *v.notEquals)))
	}
	if v.in != nil {
		cs = append(cs, search.Or(eqs(col, v.in)...))
	}
	if v.notIn != nil {
		cs = append(cs, not(search.Or(eqs(col, v.notIn)...)))
	}
	if len(cs) == 0 {
		return search.Or()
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
