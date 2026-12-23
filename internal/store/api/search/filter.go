package search

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// FilterSpec declares how the filter type F of an entity turns into a Cond. A store builds it
// once in its constructor, except a declaration with a limit that differs per request (the
// readable ids of a relation filter), which is built per request:
//
//	search.FilterSpec[storagegroup.Filter]{
//		Fields: []search.Field[storagegroup.Filter]{
//			search.UUIDField(schema.StorageGroupsID, func(f storagegroup.Filter) *query.UUIDFilter { return f.EntityID }),
//			search.StringField(schema.StorageGroupsName, func(f storagegroup.Filter) *query.StringFilter { return f.Name }),
//			search.TimeField(schema.StorageGroupsCreatedAt, func(f storagegroup.Filter) *query.TimeFilter { return f.CreatedAt }),
//			search.LabelsField(storagegroup.Type(), func(f storagegroup.Filter) *query.EntityLabelRelationFilter { return f.Labels }),
//		},
//		Nested: func(f storagegroup.Filter) search.Nested[storagegroup.Filter] {
//			return search.Nested[storagegroup.Filter]{And: f.And, Or: f.Or, Not: f.Not}
//		},
//	}
//
// A field that no constructor covers, such as a relation filter, is a Field written by hand.
// searchtest.CheckFilterColumns checks a declaration.
type FilterSpec[F any] struct {
	// Fields are the conditions of the fields of F.
	Fields []Field[F]
	// Nested reads the filters F nests. Nil is a filter that nests none.
	Nested func(F) Nested[F]
}

// Field returns the condition of one field of F, the zero Cond when the field is not set.
type Field[F any] func(F) Cond

// Nested holds the filters a filter nests. A nil list is not set. An empty And is no condition
// and an empty Or or Not is an invalid one.
type Nested[F any] struct {
	And []F // every one matches
	Or  []F // any one matches
	Not []F // none matches
}

// Cond returns the condition of f: the fields and the nested filters that are set apply
// together.
func (s FilterSpec[F]) Cond(f F) Cond {
	cs := make([]Cond, 0, len(s.Fields))
	for _, field := range s.Fields {
		cs = append(cs, field(f))
	}
	if s.Nested == nil {
		return And(cs...)
	}
	n := s.Nested(f)
	if n.And != nil {
		cs = append(cs, And(s.conds(n.And)...))
	}
	if n.Or != nil {
		cs = append(cs, Or(s.conds(n.Or)...))
	}
	if n.Not != nil {
		cs = append(cs, Not(Or(s.conds(n.Not)...)))
	}
	return And(cs...)
}

func (s FilterSpec[F]) conds(fs []F) []Cond {
	out := make([]Cond, len(fs))
	for i, f := range fs {
		out[i] = s.Cond(f)
	}
	return out
}

// UUIDField is the field of a UUID filter on an entity id column. A filter with no operator is
// no condition, an empty In or NotIn an invalid one, and NotEquals and NotIn leave the NULL rows
// out.
func UUIDField[F any, K entity.Kind](c schema.Col[entity.ID[K]], get func(F) *query.UUIDFilter) Field[F] {
	return func(f F) Cond {
		v := get(f)
		if v == nil {
			return Cond{}
		}
		return uuidOps(c, entity.NewID[K], *v)
	}
}

// StringField is the field of a string filter on a column that is never NULL (Match).
func StringField[F any, T ~string](c schema.Col[T], get func(F) *query.StringFilter) Field[F] {
	return func(f F) Cond {
		v := get(f)
		if v == nil {
			return Cond{}
		}
		return Match(c, *v)
	}
}

// NullableStringField is the field of a string filter on a column that may be NULL
// (MatchNullable): a not operator matches the NULL rows too.
func NullableStringField[F any, T ~string](c schema.Col[T], get func(F) *query.StringFilter) Field[F] {
	return func(f F) Cond {
		v := get(f)
		if v == nil {
			return Cond{}
		}
		return MatchNullable(c, *v)
	}
}

// TimeField is the field of a time filter on a column that is never NULL (Time).
func TimeField[F any](c schema.Col[time.Time], get func(F) *query.TimeFilter) Field[F] {
	return func(f F) Cond {
		v := get(f)
		if v == nil {
			return Cond{}
		}
		return Time(c, *v)
	}
}

// LabelsField is the field of a label filter on the entities of the type (Labels).
func LabelsField[F any](typ entity.Type, get func(F) *query.EntityLabelRelationFilter) Field[F] {
	return func(f F) Cond {
		v := get(f)
		if v == nil {
			return Cond{}
		}
		return Labels(typ, *v)
	}
}

// uuidOps applies the operators of f to the column c, whose values id makes from a uuid.
func uuidOps[T comparable](c schema.Col[T], id func(uuid.UUID) T, f query.UUIDFilter) Cond {
	var cs []Cond
	if f.Equals != nil {
		cs = append(cs, Eq(c, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, Not(Eq(c, id(*f.NotEquals))))
	}
	eqAll := func(vs []uuid.UUID) []Cond {
		out := make([]Cond, len(vs))
		for i, v := range vs {
			out[i] = Eq(c, id(v))
		}
		return out
	}
	if f.In != nil {
		cs = append(cs, Or(eqAll(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, Not(Or(eqAll(f.NotIn)...)))
	}
	return And(cs...)
}
