package search_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// The tests below run no SQL: the frame rejects the query before it reaches the database.

// entityOptions are the required options of the Spec of the item table.
func entityOptions() search.SpecOptions {
	return search.SpecOptions{Table: items, Entity: itemEntity, ID: colID, CreatedAt: colCreated}
}

func TestNewSpecRequiresOptions(t *testing.T) {
	cases := map[string]search.SpecOptions{}
	o := entityOptions()
	o.Entity = ""
	cases["no entity"] = o
	o = entityOptions()
	o.ID = nil
	cases["no id"] = o
	o = entityOptions()
	o.CreatedAt = nil
	cases["no created at"] = o
	o = entityOptions()
	o.Table = ""
	cases["no table"] = o
	o = entityOptions()
	o.MaxLimit = -1
	cases["negative max limit"] = o
	o = entityOptions()
	o.Joins = []search.Join{{Local: colGroup, Remote: colID}}
	cases["join of the table"] = o
	o = entityOptions()
	o.Joins = []search.Join{{}}
	cases["join without cols"] = o
	o = entityOptions()
	o.Exclude = search.Not(search.Cond{})
	cases["exclude with error"] = o
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := search.NewSpec(c); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestRejections(t *testing.T) {
	o := baseOptions()
	o.MaxLimit = 50
	s := newSpecWith(t, o)
	scopeOf := entity.RuntimeID{Type: ownerEntity}
	cases := []struct {
		name string
		q    search.Query
		kind errcode.Kind
	}{
		{"limit over the maximum", search.Query{Columns: itemColumns(), Page: query.Page{Limit: new(51)}}, errcode.InvalidInput},
		{"negative offset", search.Query{Columns: itemColumns(), Page: query.Page{Offset: new(-1)}}, errcode.InvalidInput},
		{"negative limit", search.Query{Columns: itemColumns(), Page: query.Page{Limit: new(-1)}}, errcode.InvalidInput},
		{"empty order", search.Query{Columns: itemColumns(), Order: []search.OrderBy{}}, errcode.InvalidInput},
		{"duplicate order column", search.Query{Columns: itemColumns(), Order: []search.OrderBy{
			{Ref: search.Col(colName)}, {Ref: search.Col(colName), Direction: query.Desc},
		}}, errcode.InvalidInput},
		{"order by the id", search.Query{Columns: itemColumns(), Order: []search.OrderBy{{Ref: search.Col(colID)}}}, errcode.InvalidInput},
		{"unknown direction", search.Query{Columns: itemColumns(), Order: []search.OrderBy{{Ref: search.Col(colName), Direction: 7}}}, errcode.InvalidInput},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.Statement(c.q)
			wantKind(t, err, c.kind)
			_, err = search.New(s, itemScanner{}).Global(t.Context(), nil, c.q)
			wantKind(t, err, c.kind)
		})
	}

	t.Run("no columns", func(t *testing.T) {
		_, err := search.New(s, itemScanner{}).Global(t.Context(), nil, search.Query{})
		if err != search.ErrColumnsMissing {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("scoped search without a scope", func(t *testing.T) {
		for _, scopes := range [][]entity.RuntimeID{nil, {}} {
			_, err := search.New(s, itemScanner{}).Scoped(t.Context(), nil, scopes, search.Query{Columns: itemColumns()})
			if err != search.ErrScopeMissing {
				t.Fatalf("scopes %v: err = %v", scopes, err)
			}
		}
	})
	t.Run("scoped search of an unsupported scope type", func(t *testing.T) {
		bad := []entity.RuntimeID{scopeOf, {Type: "project"}}
		_, err := search.New(s, itemScanner{}).Scoped(t.Context(), nil, bad, search.Query{Columns: itemColumns()})
		if err == nil || !strings.Contains(err.Error(), "project") {
			t.Fatalf("err = %v", err)
		}
	})
	invalidConds := map[string]search.Cond{
		"Not of an empty condition":  search.Not(search.Cond{}),
		"Exists inside Exists":       search.Exists(colTagItem, search.Exists(colTagItem, search.Cond{})),
		"Or without a condition":     search.Or(),
		"Or with an empty condition": search.Or(search.Eq(colRank, 1), search.Cond{}),
		"Match with an empty filter": search.Match(colName, query.StringFilter{}),
		"Time with an empty filter":  search.Time(colCreated, query.TimeFilter{}),
		"Eq of nil":                  search.Eq(colNoteAny, nil),
		"Eq of a nil pointer":        search.Eq(colNotePtr, nil),
		"invalid inside And":         search.And(search.Eq(colRank, 1), search.Match(colName, query.StringFilter{})),
		"invalid inside Exists":      search.Exists(colTagItem, search.Or()),
		"invalid inside Not":         search.Not(search.Eq(colNoteAny, nil)),
	}
	for name, cond := range invalidConds {
		t.Run(name, func(t *testing.T) {
			q := search.Query{Columns: itemColumns(), Where: cond}
			_, err := s.Statement(q)
			wantKind(t, err, errcode.InvalidInput)
			_, err = search.New(s, itemScanner{}).Global(t.Context(), nil, q)
			wantKind(t, err, errcode.InvalidInput)
		})
	}
	t.Run("invalid exclude fails NewSpec", func(t *testing.T) {
		_, err := search.NewSpec(search.SpecOptions{
			Table: items, Entity: itemEntity, ID: colID, CreatedAt: colCreated, Exclude: search.Or(),
		})
		if err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("a non-nil pointer value is accepted", func(t *testing.T) {
		v := "x"
		if _, err := s.Statement(search.Query{Columns: itemColumns(), Where: search.Eq(colNotePtr, &v)}); err != nil {
			t.Fatal(err)
		}
	})
}

// A column of another table fails before the query runs, in a condition, in Exists, in an
// order, in the selected columns and in the options of the Spec.
func TestForeignColumnsFailBeforeTheQuery(t *testing.T) {
	s := newSpec(t)
	groupName := search.Eq(colGroupName, "alpha")
	cases := map[string]search.Query{
		"Eq":            {Columns: itemColumns(), Where: search.Eq(colLabel, "red")},
		"IsNull":        {Columns: itemColumns(), Where: search.IsNull(colLabel)},
		"Match":         {Columns: itemColumns(), Where: search.Match(colLabel, query.StringFilter{Contains: new("r")})},
		"inside And":    {Columns: itemColumns(), Where: search.And(search.Eq(colRank, 1), groupName)},
		"inside Not":    {Columns: itemColumns(), Where: search.Not(groupName)},
		"inside Exists": {Columns: itemColumns(), Where: search.Exists(colTagItem, search.Eq(colRank, 1))},
		"order":         {Columns: itemColumns(), Order: []search.OrderBy{{Ref: search.Col(colLabel)}}},
		"selected":      {Columns: []schema.AnyCol{colID, colLabel}},
	}
	for name, q := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Statement(q); !errors.Is(err, search.ErrForeignColumn) {
				t.Fatalf("Statement: err = %v", err)
			}
			if _, err := search.New(s, itemScanner{}).Global(t.Context(), nil, q); !errors.Is(err, search.ErrForeignColumn) {
				t.Fatalf("Global: err = %v", err)
			}
			if _, err := search.New(s, itemScanner{}).Scoped(t.Context(), nil, []entity.RuntimeID{{Type: ownerEntity}}, q); !errors.Is(err, search.ErrForeignColumn) {
				t.Fatalf("Scoped: err = %v", err)
			}
		})
	}

	base := entityOptions()
	specs := map[string]search.SpecOptions{}
	o := base
	o.ID = colGroupID
	specs["id"] = o
	o = base
	o.CreatedAt = colLabel
	specs["created at"] = o
	o = base
	o.Scopes = map[entity.Type]schema.AnyCol{ownerEntity: colGroupID}
	specs["scope"] = o
	o = base
	o.Joins = []search.Join{{Local: colGroupID, Remote: colGroupID}}
	specs["join local"] = o
	for name, opt := range specs {
		t.Run("spec "+name, func(t *testing.T) {
			_, err := search.NewSpec(opt)
			if !errors.Is(err, search.ErrForeignColumn) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	s := newSpec(t)
	m := orderMap()
	asc := func(f orderField) query.Order[orderField] {
		return query.Order[orderField]{Field: f, Direction: query.Asc}
	}

	if got, err := search.Resolve(s, m, nil); got != nil || err != nil {
		t.Fatalf("a nil order is the default: %v, %v", got, err)
	}
	cases := map[string][]query.Order[orderField]{
		"empty list":      {},
		"unknown field":   {asc(99)},
		"duplicate field": {asc(byName), asc(byRank), asc(byName)},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := search.Resolve(s, m, in)
			wantKind(t, err, errcode.InvalidInput)
		})
	}
	got, err := search.Resolve(s, m, []query.Order[orderField]{asc(byRank), {Field: byName, Direction: query.Desc}})
	if err != nil || len(got) != 2 || got[0].Ref != search.Col(colRank) || got[1].Direction != query.Desc {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestStatement(t *testing.T) {
	s := newSpec(t)
	q := search.Query{
		Columns: itemColumns(),
		Where:   search.And(search.Eq(colName, "x'; DROP TABLE search_items; --"), search.Eq(colRank, 3)),
	}
	stmt, err := s.Statement(q)
	if err != nil {
		t.Fatal(err)
	}
	sql, args := stmt.SQL, stmt.Args
	if strings.Contains(sql, "DROP") || strings.Contains(sql, "x'") {
		t.Errorf("a value reached the SQL text: %s", sql)
	}
	if !strings.Contains(sql, `ORDER BY "search_items"."created_at" DESC, "search_items"."id" DESC`) {
		t.Errorf("default order: %s", sql)
	}
	if strings.Contains(sql, "SELECT *") {
		t.Errorf("SQL has a star: %s", sql)
	}
	if args[0] != "x'; DROP TABLE search_items; --" || args[1] != 3 {
		t.Errorf("args = %v", args)
	}

	// A joined table is in the statement only when an order reaches it.
	if strings.Contains(sql, "JOIN") {
		t.Errorf("unused join: %s", sql)
	}
	order, err := search.Resolve(s, orderMap(), []query.Order[orderField]{{Field: byGroupName, Direction: query.Asc}})
	if err != nil {
		t.Fatal(err)
	}
	stmt, err = s.Statement(search.Query{Columns: itemColumns(), Order: order})
	if err != nil {
		t.Fatal(err)
	}
	sql = stmt.SQL
	if !strings.Contains(sql, `LEFT JOIN "search_groups" ON "search_groups"."id" = "search_items"."group_id"`) {
		t.Errorf("join: %s", sql)
	}
}
