package search_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

const (
	colTags  schema.Col[[]string]       = "search_items.tags"
	colPrice schema.Col[pgtype.Numeric] = "search_items.price"

	numTags schema.Col[[]string] = "search_nums.tags"

	projectEntity entity.Type = "project"
)

// whereSQL returns the WHERE clause and the arguments of a global search of the items.
func whereSQL(t *testing.T, w search.Cond) (string, []any) {
	t.Helper()
	st, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: w})
	if err != nil {
		t.Fatal(err)
	}
	sql := st.SQL
	const from = ` FROM "search_items" WHERE `
	i := strings.LastIndex(sql, from)
	j := strings.LastIndex(sql, " ORDER BY ")
	if i < 0 {
		t.Fatalf("no WHERE in %s", sql)
	}
	return sql[i+len(from) : j], st.Args[:len(st.Args)-1]
}

func TestIntConditionSQL(t *testing.T) {
	one, two := int64(1), int64(2)
	cases := []struct {
		name string
		f    query.IntFilter
		sql  string
		args []any
	}{
		{"range", query.IntFilter{GreaterThanOrEqual: &one, LessThan: &two},
			`("search_items"."rank" >= $1::bigint AND "search_items"."rank" < $2::bigint)`, []any{one, two}},
		{"equals and not equals", query.IntFilter{Equals: &one, NotEquals: &two},
			`("search_items"."rank" = $1::bigint AND "search_items"."rank" <> $2::bigint)`, []any{one, two}},
		{"greater and less or equal", query.IntFilter{GreaterThan: &one, LessThanOrEqual: &two},
			`("search_items"."rank" > $1::bigint AND "search_items"."rank" <= $2::bigint)`, []any{one, two}},
		{"in and not in", query.IntFilter{In: []int64{1, 2}, NotIn: []int64{3}},
			`("search_items"."rank" = ANY($1::bigint[]) AND "search_items"."rank" <> ALL($2::bigint[]))`, []any{[]int64{1, 2}, []int64{3}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql, args := whereSQL(t, search.Int(colRank, c.f))
			if sql != c.sql {
				t.Errorf("sql = %s\nwant %s", sql, c.sql)
			}
			if len(args) != len(c.args) {
				t.Fatalf("args = %v, want %v", args, c.args)
			}
			for i := range args {
				if !equalArg(args[i], c.args[i]) {
					t.Errorf("arg %d = %v, want %v", i, args[i], c.args[i])
				}
			}
		})
	}
}

func equalArg(a, b any) bool {
	if x, ok := a.([]int64); ok {
		return slices.Equal(x, b.([]int64))
	}
	return a == b
}

func TestNumericConditionSQL(t *testing.T) {
	lo, hi := query.Decimal("0.50"), query.Decimal("12")
	sql, args := whereSQL(t, search.Numeric(colPrice, query.DecimalFilter{GreaterThanOrEqual: &lo, LessThan: &hi}))
	want := `("search_items"."price" >= $1::text::numeric AND "search_items"."price" < $2::text::numeric)`
	if sql != want || args[0] != "0.50" || args[1] != "12" {
		t.Errorf("sql = %s, args = %v", sql, args)
	}
}

func TestStringListConditionSQL(t *testing.T) {
	cases := []struct {
		name string
		f    query.StringFilter
		sql  string
	}{
		{"in", query.StringFilter{In: []string{"a", "b"}}, `("search_items"."name" = ANY($1::text[]))`},
		{"not in", query.StringFilter{NotIn: []string{"a"}}, `("search_items"."name" <> ALL($1::text[]))`},
		{"in ignoring case", query.StringFilter{IIn: []string{"A"}},
			`(lower("search_items"."name") = ANY(ARRAY(SELECT lower(x) FROM unnest($1::text[]) AS x)))`},
		{"not in ignoring case", query.StringFilter{INotIn: []string{"A"}},
			`(lower("search_items"."name") <> ALL(ARRAY(SELECT lower(x) FROM unnest($1::text[]) AS x)))`},
		{"an empty list is an operator", query.StringFilter{In: []string{}}, `("search_items"."name" = ANY($1::text[]))`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql, _ := whereSQL(t, search.Match(colName, c.f))
			if sql != c.sql {
				t.Errorf("sql = %s\nwant %s", sql, c.sql)
			}
		})
	}
}

func TestArrayConditionSQL(t *testing.T) {
	t.Run("equals only is an overlap", func(t *testing.T) {
		sql, args := whereSQL(t, search.ArrayAny(colTags, query.StringFilter{Equals: new("prod")}))
		if want := `"search_items"."tags" && $1`; sql != want || !slices.Equal(args[0].([]string), []string{"prod"}) {
			t.Errorf("sql = %s, args = %v", sql, args)
		}
	})
	t.Run("in only is an overlap", func(t *testing.T) {
		sql, args := whereSQL(t, search.ArrayAny(colTags, query.StringFilter{In: []string{"a", "b"}}))
		if want := `"search_items"."tags" && $1`; sql != want || len(args[0].([]string)) != 2 {
			t.Errorf("sql = %s, args = %v", sql, args)
		}
	})
	t.Run("equals with another operator reads the elements", func(t *testing.T) {
		sql, _ := whereSQL(t, search.ArrayAny(colTags, query.StringFilter{Equals: new("prod"), StartsWith: new("p")}))
		if !strings.HasPrefix(sql, "EXISTS (SELECT 1 FROM unnest(") {
			t.Errorf("sql = %s", sql)
		}
	})
	t.Run("any element matches", func(t *testing.T) {
		sql, args := whereSQL(t, search.ArrayAny(colTags, query.StringFilter{IEquals: new("Prod")}))
		want := `EXISTS (SELECT 1 FROM unnest("search_items"."tags") AS _e(v) WHERE (_e.v ILIKE $1))`
		if sql != want || args[0] != "Prod" {
			t.Errorf("sql = %s, args = %v", sql, args)
		}
	})
	t.Run("contains every value", func(t *testing.T) {
		sql, _ := whereSQL(t, search.ArrayContains(colTags, []string{"a", "b"}))
		if want := `"search_items"."tags" @> $1`; sql != want {
			t.Errorf("sql = %s", sql)
		}
	})
}

func TestNotOrNullSQL(t *testing.T) {
	sql, _ := whereSQL(t, search.NotOrNull(colNotePtr, search.Eq(colNote, "x")))
	if want := `("search_items"."note" IS NULL OR NOT ("search_items"."note" = $1))`; sql != want {
		t.Errorf("sql = %s", sql)
	}
}

func TestNewConditionsRejectABadRequest(t *testing.T) {
	bad := query.Decimal("1e5")
	cases := map[string]search.Cond{
		"Int with an empty filter":     search.Int(colRank, query.IntFilter{}),
		"Numeric with an empty filter": search.Numeric(colPrice, query.DecimalFilter{}),
		"Numeric with text":            search.Numeric(colPrice, query.DecimalFilter{Equals: &bad}),
		"ArrayAny with an empty":       search.ArrayAny(colTags, query.StringFilter{}),
		"ArrayContains with no value":  search.ArrayContains(colTags, nil),
		"Match with empty lists only":  search.Match(colName, query.StringFilter{}),
	}
	s := newSpec(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.Statement(search.Query{Columns: itemColumns(), Where: c})
			if !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

const (
	memberItem    schema.Col[uuid.UUID] = "search_members.item_id"
	memberProject schema.Col[uuid.UUID] = "search_members.project_id"
	memberActive  schema.Col[bool]      = "search_members.active"
)

func linkOptions() search.SpecOptions {
	o := baseOptions()
	o.ScopeLinks = map[entity.Type]search.ScopeLink{
		projectEntity: {Key: memberItem, Scope: memberProject, Where: search.Eq(memberActive, true)},
	}
	return o
}

func TestScopeLinkSQL(t *testing.T) {
	s := newSpecWith(t, linkOptions())
	project := uuid.MustParse("00000000-0000-0000-0000-0000000000f1")
	owner := uuid.MustParse("00000000-0000-0000-0000-0000000000f2")
	scopes := []entity.RuntimeID{{Type: projectEntity, UUID: project}, {Type: ownerEntity, UUID: owner}}
	st, err := s.ScopedStatement(scopes, search.Query{Columns: itemColumns()})
	if err != nil {
		t.Fatal(err)
	}
	want := ` WHERE (EXISTS (SELECT 1 FROM "search_members" WHERE "search_members"."item_id" = "search_items"."id" AND ` +
		`"search_members"."project_id" = ANY($1) AND "search_members"."active" = $2) OR "search_items"."owner_id" = ANY($3))`
	if !strings.Contains(st.SQL, want) {
		t.Errorf("sql = %s\nwant it to hold %s", st.SQL, want)
	}
}

func TestScopeLinkRejectsAWrongSpec(t *testing.T) {
	cases := map[string]func(*search.SpecOptions){
		"key of the spec table": func(o *search.SpecOptions) {
			o.ScopeLinks[projectEntity] = search.ScopeLink{Key: colID, Scope: memberProject}
		},
		"scope of another table": func(o *search.SpecOptions) {
			o.ScopeLinks[projectEntity] = search.ScopeLink{Key: memberItem, Scope: colGroupID}
		},
		"no key": func(o *search.SpecOptions) {
			o.ScopeLinks[projectEntity] = search.ScopeLink{Scope: memberProject}
		},
		"invalid where": func(o *search.SpecOptions) {
			o.ScopeLinks[projectEntity] = search.ScopeLink{Key: memberItem, Scope: memberProject, Where: search.Or()}
		},
		"type in the columns and the links": func(o *search.SpecOptions) {
			o.ScopeLinks[ownerEntity] = search.ScopeLink{Key: memberItem, Scope: memberProject}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			o := linkOptions()
			mutate(&o)
			if _, err := search.NewSpec(o); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	t.Run("a link where names a column of another table", func(t *testing.T) {
		o := linkOptions()
		o.ScopeLinks[projectEntity] = search.ScopeLink{Key: memberItem, Scope: memberProject, Where: search.Eq(colRank, 1)}
		s := newSpecWith(t, o)
		_, err := s.ScopedStatement([]entity.RuntimeID{{Type: projectEntity}}, search.Query{Columns: itemColumns()})
		if !errors.Is(err, search.ErrForeignColumn) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestMatchNullableSQL(t *testing.T) {
	sql, _ := whereSQL(t, search.MatchNullable(colName, query.StringFilter{StartsWith: new("a"), NotEquals: new("x")}))
	want := `(("search_items"."name" LIKE $1) AND ("search_items"."name" IS NULL OR NOT (("search_items"."name" = $2))))`
	if sql != want {
		t.Errorf("sql = %s\nwant %s", sql, want)
	}
	_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: search.MatchNullable(colName, query.StringFilter{})})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("err = %v", err)
	}
}

func TestTimeNullableSQL(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		filter query.TimeFilter
		want   string
	}{
		{"before", query.TimeFilter{Before: &at}, `("search_items"."created_at" < $1)`},
		{"after", query.TimeFilter{After: &at}, `("search_items"."created_at" > $1)`},
		{"equals", query.TimeFilter{Equals: &at}, `("search_items"."created_at" = $1)`},
		{"not equals", query.TimeFilter{NotEquals: &at},
			`("search_items"."created_at" IS NULL OR NOT (("search_items"."created_at" = $1)))`},
		{"not equals with after", query.TimeFilter{After: &at, NotEquals: &at},
			`(("search_items"."created_at" > $1) AND ("search_items"."created_at" IS NULL OR NOT (("search_items"."created_at" = $2))))`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if sql, _ := whereSQL(t, search.TimeNullable(colCreated, c.filter)); sql != c.want {
				t.Errorf("sql = %s\nwant %s", sql, c.want)
			}
		})
	}
	_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: search.TimeNullable(colCreated, query.TimeFilter{})})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("err = %v", err)
	}
}

func TestIntNullableSQL(t *testing.T) {
	one, two := int64(1), int64(2)
	const notEq = `("search_items"."rank" IS NULL OR NOT (("search_items"."rank" = $1::bigint)))`
	cases := []struct {
		name   string
		filter query.IntFilter
		want   string
	}{
		{"equals", query.IntFilter{Equals: &one}, `("search_items"."rank" = $1::bigint)`},
		{"in", query.IntFilter{In: []int64{1}}, `("search_items"."rank" = ANY($1::bigint[]))`},
		{"greater than", query.IntFilter{GreaterThan: &one}, `("search_items"."rank" > $1::bigint)`},
		{"greater than or equal", query.IntFilter{GreaterThanOrEqual: &one}, `("search_items"."rank" >= $1::bigint)`},
		{"less than", query.IntFilter{LessThan: &one}, `("search_items"."rank" < $1::bigint)`},
		{"less than or equal", query.IntFilter{LessThanOrEqual: &one}, `("search_items"."rank" <= $1::bigint)`},
		{"not equals", query.IntFilter{NotEquals: &one}, notEq},
		{"not in", query.IntFilter{NotIn: []int64{1}},
			`("search_items"."rank" IS NULL OR NOT (("search_items"."rank" = ANY($1::bigint[]))))`},
		{"not equals and not in with equals", query.IntFilter{Equals: &two, NotEquals: &one, NotIn: []int64{1}},
			`(("search_items"."rank" = $1::bigint) AND ("search_items"."rank" IS NULL OR NOT (("search_items"."rank" = $2::bigint))) AND ("search_items"."rank" IS NULL OR NOT (("search_items"."rank" = ANY($3::bigint[])))))`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if sql, _ := whereSQL(t, search.IntNullable(colRank, c.filter)); sql != c.want {
				t.Errorf("sql = %s\nwant %s", sql, c.want)
			}
		})
	}
	_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: search.IntNullable(colRank, query.IntFilter{})})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("err = %v", err)
	}
}

func TestNumericNullableSQL(t *testing.T) {
	one, two := query.Decimal("1"), query.Decimal("2")
	cases := []struct {
		name   string
		filter query.DecimalFilter
		want   string
	}{
		{"equals", query.DecimalFilter{Equals: &one}, `("search_items"."price" = $1::text::numeric)`},
		{"greater than", query.DecimalFilter{GreaterThan: &one}, `("search_items"."price" > $1::text::numeric)`},
		{"greater than or equal", query.DecimalFilter{GreaterThanOrEqual: &one}, `("search_items"."price" >= $1::text::numeric)`},
		{"less than", query.DecimalFilter{LessThan: &one}, `("search_items"."price" < $1::text::numeric)`},
		{"less than or equal", query.DecimalFilter{LessThanOrEqual: &one}, `("search_items"."price" <= $1::text::numeric)`},
		{"not equals", query.DecimalFilter{NotEquals: &one},
			`("search_items"."price" IS NULL OR NOT (("search_items"."price" = $1::text::numeric)))`},
		{"not equals with less than", query.DecimalFilter{NotEquals: &one, LessThan: &two},
			`(("search_items"."price" < $1::text::numeric) AND ("search_items"."price" IS NULL OR NOT (("search_items"."price" = $2::text::numeric))))`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if sql, _ := whereSQL(t, search.NumericNullable(colPrice, c.filter)); sql != c.want {
				t.Errorf("sql = %s\nwant %s", sql, c.want)
			}
		})
	}
	bad := query.Decimal("x")
	for _, f := range []query.DecimalFilter{{}, {NotEquals: &bad}} {
		_, err := newSpec(t).Statement(search.Query{Columns: itemColumns(), Where: search.NumericNullable(colPrice, f)})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("err = %v", err)
		}
	}
}

// The condition of the readable sessions binds every value, and one without a user fails the
// search rather than matching every session.
func TestReadableSessionSQL(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Sessions, Entity: entity.SessionKind{}.Type(), ID: schema.SessionsID, CreatedAt: schema.SessionsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	of := func(user entity.UserID) search.Query {
		return search.Query{Columns: []schema.AnyCol{schema.SessionsID}, Where: search.ReadableSession(schema.SessionsID, user)}
	}
	st, err := spec.Statement(of(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`pn.entity_id = "sessions"."id"`, "pn.entity_type = $1", "pur.user_id = $2", "& $3 <> 0"} {
		if !strings.Contains(st.SQL, want) {
			t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
		}
	}
	if _, err := spec.Statement(of(entity.UserID{})); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("without a user = %v, want InvalidInput", err)
	}
}
