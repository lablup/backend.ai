package searchtest

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// FilterCase is a filter that sets one field and the condition the field makes of it, written
// with the column the field names.
type FilterCase[F any] struct {
	Filter F
	Want   search.Cond
}

// CheckFilterColumns checks the declaration of the filter type F without a database. The zero
// filter must make no condition: a condition every search applies is the Exclude of the Spec,
// and a default of a field is added outside the FilterSpec. cases has one entry for each field
// of F, keyed by the field name, but And, Or and Not: a field with no entry fails the test, so
// does a filter whose clause or bind arguments differ from those of Want. The fields And, Or
// and Not of F are checked with the filters of the cases.
// Write the case of a column that may be NULL with a not operator (NotEquals): with Equals
// alone, Match and MatchNullable make the same SQL.
func CheckFilterColumns[F any](t testing.TB, s *search.Spec, filters search.FilterSpec[F], cases map[string]FilterCase[F]) {
	t.Helper()
	var zero F
	if !filters.Cond(zero).IsZero() {
		t.Error("the zero filter makes a condition")
	}
	names := slices.Sorted(maps.Keys(cases))
	if len(names) == 0 {
		t.Fatal("no case")
	}

	fields := reflect.TypeFor[F]()
	var nested []string
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		switch name {
		case "And", "Or", "Not":
			nested = append(nested, name)
		default:
			if _, ok := cases[name]; !ok {
				t.Errorf("field %s has no case", name)
			}
		}
	}

	for _, name := range names {
		c := cases[name]
		v := reflect.ValueOf(c.Filter)
		for i := range fields.NumField() {
			if set := !v.Field(i).IsZero(); set != (fields.Field(i).Name == name) {
				t.Errorf("case %s: the filter sets another field than %s, or does not set it", name, name)
				break
			}
		}
		if c.Want.IsZero() {
			t.Errorf("case %s: no Want", name)
		}
		checkClause(t, s, clauseCheck{field: name, got: filters.Cond(c.Filter), want: c.Want})
	}
	// A nested check needs the conditions of the fields.
	if t.Failed() {
		return
	}
	for _, name := range nested {
		checkNested(t, s, filters, nestedCase[F]{field: name, a: cases[names[0]].Filter, b: cases[names[len(names)-1]].Filter})
	}
}

// nestedCase is the And, Or or Not field of F and two filters for it.
type nestedCase[F any] struct {
	field string
	a, b  F
}

// checkNested checks the And, Or or Not field of F with the filters of two cases: the field
// makes the same clause as search.And, search.Or or the search.Not of search.Or of their
// conditions.
func checkNested[F any](t testing.TB, s *search.Spec, filters search.FilterSpec[F], n nestedCase[F]) {
	t.Helper()
	name, a, b := n.field, n.a, n.b
	var f F
	list := reflect.ValueOf(&f).Elem().FieldByName(name)
	list.Set(reflect.Append(list, reflect.ValueOf(a), reflect.ValueOf(b)))
	x, y := filters.Cond(a), filters.Cond(b)
	var want search.Cond
	switch name {
	case "And":
		want = search.And(x, y)
	case "Or":
		want = search.Or(x, y)
	default:
		want = search.Not(search.Or(x, y))
	}
	checkClause(t, s, clauseCheck{field: name, got: filters.Cond(f), want: want})
}

// clauseCheck is the condition a field of F made and the one it should make.
type clauseCheck struct {
	field     string
	got, want search.Cond
}

// checkClause fails the test when the two conditions of c differ in the WHERE clause or in the
// bind arguments of a global search.
func checkClause(t testing.TB, s *search.Spec, c clauseCheck) {
	t.Helper()
	g, w := whereClause(t, s, c.got), whereClause(t, s, c.want)
	if g.SQL != w.SQL || !reflect.DeepEqual(g.Args, w.Args) {
		t.Errorf("field %s: WHERE %s %v, want %s %v", c.field, g.SQL, g.Args, w.SQL, w.Args)
	}
}

// whereClause returns the WHERE clause, "" without one, and the arguments of a global search
// with the condition.
func whereClause(t testing.TB, s *search.Spec, c search.Cond) search.Statement {
	t.Helper()
	st, err := s.Statement(search.Query{Where: c, Columns: []schema.AnyCol{s.IDColumn()}, Skip: query.Skip{Total: true}})
	if err != nil {
		t.Fatal(err)
	}
	_, where, _ := strings.Cut(st.SQL, " WHERE ")
	if i := strings.LastIndex(where, " ORDER BY "); i >= 0 {
		where = where[:i]
	}
	st.SQL = where
	return st
}
