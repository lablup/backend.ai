package search_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// itemFilter is the filter type of the items of the tests.
type itemFilter struct {
	Owner *query.UUIDFilter
	Name  *query.StringFilter

	And []itemFilter
	Or  []itemFilter
	Not []itemFilter
}

func itemFilters() search.FilterSpec[itemFilter] {
	return search.FilterSpec[itemFilter]{
		Fields: []search.Field[itemFilter]{
			search.UUIDField(colOwnerID, func(f itemFilter) *query.UUIDFilter { return f.Owner }),
			search.StringField(colName, func(f itemFilter) *query.StringFilter { return f.Name }),
		},
		Nested: func(f itemFilter) search.Nested[itemFilter] {
			return search.Nested[itemFilter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

func TestFilterSpecSQL(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ida, idb := entity.NewID[entity.UserKind](a), entity.NewID[entity.UserKind](b)
	x, y := "x", "y"
	nx, ny := itemFilter{Name: &query.StringFilter{Equals: &x}}, itemFilter{Name: &query.StringFilter{Equals: &y}}
	const owner, name = `"search_items"."owner_id"`, `"search_items"."name"`
	eqName := func(n string) string { return "(" + name + " = " + n + ")" }
	cases := []struct {
		name string
		f    itemFilter
		sql  string
		args []any
	}{
		{"equals", itemFilter{Owner: &query.UUIDFilter{Equals: &a}}, owner + " = $1", []any{ida}},
		{"not equals leaves the NULL rows out", itemFilter{Owner: &query.UUIDFilter{NotEquals: &a}},
			"NOT (" + owner + " = $1)", []any{ida}},
		{"in", itemFilter{Owner: &query.UUIDFilter{In: []uuid.UUID{a, b}}},
			"(" + owner + " = $1 OR " + owner + " = $2)", []any{ida, idb}},
		{"not in leaves the NULL rows out", itemFilter{Owner: &query.UUIDFilter{NotIn: []uuid.UUID{a, b}}},
			"NOT ((" + owner + " = $1 OR " + owner + " = $2))", []any{ida, idb}},
		{"operators of one filter apply together", itemFilter{Owner: &query.UUIDFilter{NotEquals: &a, In: []uuid.UUID{a, b}}},
			"(NOT (" + owner + " = $1) AND (" + owner + " = $2 OR " + owner + " = $3))", []any{ida, ida, idb}},
		{"fields apply together", itemFilter{Owner: &query.UUIDFilter{Equals: &a}, Name: nx.Name},
			"(" + owner + " = $1 AND " + eqName("$2") + ")", []any{ida, x}},
		{"and", itemFilter{And: []itemFilter{nx, ny}}, "(" + eqName("$1") + " AND " + eqName("$2") + ")", []any{x, y}},
		{"or", itemFilter{Or: []itemFilter{nx, ny}}, "(" + eqName("$1") + " OR " + eqName("$2") + ")", []any{x, y}},
		{"not is none of them", itemFilter{Not: []itemFilter{nx, ny}},
			"NOT ((" + eqName("$1") + " OR " + eqName("$2") + "))", []any{x, y}},
		{"nested beside a field", itemFilter{Name: nx.Name, Or: []itemFilter{{Not: []itemFilter{ny}}, {And: []itemFilter{nx}}}},
			"(" + eqName("$1") + " AND (NOT (" + eqName("$2") + ") OR " + eqName("$3") + "))", []any{x, y, x}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql, args := whereSQL(t, itemFilters().Cond(c.f))
			if sql != c.sql {
				t.Errorf("sql = %s\nwant %s", sql, c.sql)
			}
			if !reflect.DeepEqual(args, c.args) {
				t.Errorf("args = %v, want %v", args, c.args)
			}
		})
	}
}

func TestFilterSpecUnsetAndEmpty(t *testing.T) {
	noCondition := map[string]itemFilter{
		"zero filter":                     {},
		"UUID filter without an operator": {Owner: &query.UUIDFilter{}},
		"empty and":                       {And: []itemFilter{}},
		"and of a zero filter":            {And: []itemFilter{{}}},
	}
	for name, f := range noCondition {
		if c := itemFilters().Cond(f); !c.IsZero() {
			t.Errorf("%s: a condition, want none", name)
		}
	}
	invalid := map[string]itemFilter{
		"empty in":                       {Owner: &query.UUIDFilter{In: []uuid.UUID{}}},
		"empty not in":                   {Owner: &query.UUIDFilter{NotIn: []uuid.UUID{}}},
		"string filter without operator": {Name: &query.StringFilter{}},
		"empty or":                       {Or: []itemFilter{}},
		"empty not":                      {Not: []itemFilter{}},
		"or with a zero filter":          {Or: []itemFilter{{}}},
		"not of a zero filter":           {Not: []itemFilter{{}}},
	}
	for name, f := range invalid {
		_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: itemFilters().Cond(f)})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
}

func TestNullableStringField(t *testing.T) {
	spec := search.FilterSpec[itemFilter]{Fields: []search.Field[itemFilter]{
		search.NullableStringField(colNote, func(f itemFilter) *query.StringFilter { return f.Name }),
	}}
	x := "x"
	const note = `"search_items"."note"`
	cases := []struct {
		name string
		f    itemFilter
		sql  string
		args []any
	}{
		{"equals leaves the NULL rows out", itemFilter{Name: &query.StringFilter{Equals: &x}}, "(" + note + " = $1)", []any{x}},
		{"not equals matches the NULL rows", itemFilter{Name: &query.StringFilter{NotEquals: &x}},
			"(" + note + " IS NULL OR NOT ((" + note + " = $1)))", []any{x}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql, args := whereSQL(t, spec.Cond(c.f))
			if sql != c.sql || !reflect.DeepEqual(args, c.args) {
				t.Errorf("WHERE %s %v\nwant %s %v", sql, args, c.sql, c.args)
			}
		})
	}
	if !spec.Cond(itemFilter{}).IsZero() {
		t.Error("an unset field makes a condition")
	}
	_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: spec.Cond(itemFilter{Name: &query.StringFilter{}})})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("empty filter: %v, want InvalidInput", err)
	}
}

func TestFilterSpecHandWrittenField(t *testing.T) {
	spec := search.FilterSpec[itemFilter]{Fields: []search.Field[itemFilter]{
		func(itemFilter) search.Cond { return search.IsNull(colNote) },
	}}
	if sql, _ := whereSQL(t, spec.Cond(itemFilter{})); sql != `"search_items"."note" IS NULL` {
		t.Errorf("sql = %s", sql)
	}
}
