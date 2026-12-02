package search_test

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	"github.com/lablup/backend.ai/internal/store/postgres/search/searchtest"
)

// The tables of the tests are temporary tables of the entity "item", not of the real schema.
const (
	items  schema.Table = "search_items"
	groups schema.Table = "search_groups"
	tags   schema.Table = "search_tags"

	colID      schema.Column = "id"
	colName    schema.Column = "name"
	colRank    schema.Column = "rank"
	colStatus  schema.Column = "status"
	colOwner   schema.Column = "owner_id"
	colGroup   schema.Column = "group_id"
	colCreated schema.Column = "created_at"
	colItem    schema.Column = "item_id"
	colLabel   schema.Column = "label"

	itemEntity  entity.Type = "item"
	ownerEntity entity.Type = "owner"
)

type orderField int

const (
	byCreated orderField = iota
	byName
	byRank
	byGroupName
	byNote
)

func orderMap() search.OrderMap[orderField] {
	return search.OrderMap[orderField]{
		byCreated:   search.Col(items, colCreated),
		byName:      search.Col(items, colName),
		byRank:      search.Col(items, colRank),
		byGroupName: search.Col(groups, colName),
	}
}

func newSpec(t testing.TB, opts ...search.SpecOption) *search.Spec {
	t.Helper()
	base := []search.SpecOption{
		search.WithEntity(itemEntity),
		search.WithID(colID),
		search.WithCreatedAt(colCreated),
		search.WithScope(ownerEntity, colOwner),
		search.WithJoin(search.Join{Table: groups, Local: colGroup, Remote: colID}),
	}
	s, err := search.NewSpec(items, append(base, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type item struct {
	ID   uuid.UUID
	Name string
	Rank int
}

func scanItem(r search.Row) (item, error) {
	var it item
	err := r.Scan(&it.ID, &it.Name, &it.Rank)
	return it, err
}

func itemColumns() []schema.Column { return []schema.Column{colID, colName, colRank} }

func ptr[T any](v T) *T { return &v }

func uid(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", n)) }

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("err = %v, want kind %s", err, kind)
	}
}

// seed creates the tables and these rows (ordinal: name, rank, group, status, owner, created_at):
//
//	1: apple 3 alpha active o1 T0       2: banana 1 beta active o1 T0
//	3: apple 2 gamma active o2 T0+1h    4: cherry 2 alpha deleted o2 T0+1h
//	5: 100%_sure 5 beta active o1 T0+2h 6: elder 1 gamma active o3 T0+3h
//	7: durian 4 alpha active o3 T0+3h
func seed(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	ddl := []string{
		`CREATE TABLE search_groups (id uuid PRIMARY KEY, name text NOT NULL)`,
		`CREATE TABLE search_items (
			id uuid PRIMARY KEY, group_id uuid NOT NULL REFERENCES search_groups (id),
			owner_id uuid NOT NULL, name text NOT NULL, rank int NOT NULL, status text NOT NULL,
			created_at timestamptz NOT NULL, note text)`,
		`CREATE TABLE search_tags (id uuid PRIMARY KEY, item_id uuid NOT NULL REFERENCES search_items (id), label text NOT NULL)`,
		`CREATE INDEX ON search_items (created_at, id)`,
		`CREATE INDEX ON search_items (name, id)`,
		`CREATE INDEX ON search_items (rank, id)`,
		`CREATE INDEX ON search_items (group_id)`,
		`CREATE INDEX ON search_groups (name, id)`,
		`CREATE INDEX ON search_tags (item_id)`,
	}
	for _, q := range ddl {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for n, name := range map[int]string{1: "alpha", 2: "beta", 3: "gamma"} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_groups (id, name) VALUES ($1, $2)`, uid(n), name); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []struct {
		n      int
		name   string
		rank   int
		group  int
		status string
		owner  int
		at     time.Duration
	}{
		{1, "apple", 3, 1, "active", 1, 0},
		{2, "banana", 1, 2, "active", 1, 0},
		{3, "apple", 2, 3, "active", 2, time.Hour},
		{4, "cherry", 2, 1, "deleted", 2, time.Hour},
		{5, "100%_sure", 5, 2, "active", 1, 2 * time.Hour},
		{6, "elder", 1, 3, "active", 3, 3 * time.Hour},
		{7, "durian", 4, 1, "active", 3, 3 * time.Hour},
	}
	for _, r := range rows {
		_, err := pool.Exec(ctx, `INSERT INTO search_items (id, group_id, owner_id, name, rank, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, uid(r.n), uid(r.group), uid(100+r.owner), r.name, r.rank, r.status, t0.Add(r.at))
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, tg := range []struct {
		item  int
		label string
	}{{1, "red"}, {1, "big"}, {3, "red"}, {5, "blue"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_tags (id, item_id, label) VALUES ($1, $2, $3)`, uid(200+i), uid(tg.item), tg.label); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

// ids returns the ordinals of the items. The ordinal is the number in the last 12 digits of the id.
func ordinals(its []item) []int {
	out := make([]int, len(its))
	for i, it := range its {
		var n int
		if _, err := fmt.Sscanf(it.ID.String()[24:], "%d", &n); err != nil {
			panic(err)
		}
		out[i] = n
	}
	return out
}

func adminQuery(order []search.OrderBy, page query.Page, where search.Cond) search.Query {
	return search.Query{Where: where, Order: order, Page: page, Columns: itemColumns()}
}

func TestOrder(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	m := orderMap()
	order := func(os ...query.Order[orderField]) []search.OrderBy {
		t.Helper()
		out, err := search.Resolve(s, m, os)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	cases := []struct {
		name  string
		order []search.OrderBy
		want  []int
	}{
		// created_at DESC, then id DESC: 7 and 6 share a time, as do 4 and 3, and 2 and 1.
		{"default", nil, []int{7, 6, 5, 4, 3, 2, 1}},
		{"created asc ties by id asc", order(query.Order[orderField]{Field: byCreated, Direction: query.Asc}), []int{1, 2, 3, 4, 5, 6, 7}},
		{"rank asc ties by id asc", order(query.Order[orderField]{Field: byRank, Direction: query.Asc}), []int{2, 6, 3, 4, 1, 7, 5}},
		{"rank desc ties by id desc", order(query.Order[orderField]{Field: byRank, Direction: query.Desc}), []int{5, 7, 1, 4, 3, 6, 2}},
		{"name asc then rank desc", order(
			query.Order[orderField]{Field: byName, Direction: query.Asc},
			query.Order[orderField]{Field: byRank, Direction: query.Desc}), []int{5, 1, 3, 2, 4, 7, 6}},
		{"nested group name desc", order(query.Order[orderField]{Field: byGroupName, Direction: query.Desc}), []int{6, 3, 5, 2, 7, 4, 1}},
		{"nested group name asc then rank asc", order(
			query.Order[orderField]{Field: byGroupName, Direction: query.Asc},
			query.Order[orderField]{Field: byRank, Direction: query.Asc}), []int{4, 1, 7, 2, 5, 6, 3}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.AdminSearch(t.Context(), pool, s, adminQuery(c.order, query.Page{Limit: ptr(20)}, search.Cond{}), scanItem)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("order = %v, want %v", got, c.want)
			}
			if res.Total != 7 {
				t.Errorf("total = %d, want 7", res.Total)
			}
		})
	}
}

func TestOffsetPage(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	cases := []struct {
		name                 string
		page                 query.Page
		want                 []int
		hasNext, hasPrevious bool
	}{
		{"default limit holds all", query.Page{}, []int{7, 6, 5, 4, 3, 2, 1}, false, false},
		{"first page", query.Page{Limit: ptr(3)}, []int{7, 6, 5}, true, false},
		{"middle page", query.Page{Limit: ptr(3), Offset: ptr(3)}, []int{4, 3, 2}, true, true},
		{"last page", query.Page{Limit: ptr(3), Offset: ptr(6)}, []int{1}, false, true},
		{"exact end", query.Page{Limit: ptr(7)}, []int{7, 6, 5, 4, 3, 2, 1}, false, false},
		{"offset past the end keeps the total", query.Page{Limit: ptr(3), Offset: ptr(50)}, []int{}, false, true},
		{"limit zero", query.Page{Limit: ptr(0)}, []int{}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.AdminSearch(t.Context(), pool, s, adminQuery(nil, c.page, search.Cond{}), scanItem)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
			if res.Total != 7 || res.HasNext != c.hasNext || res.HasPrevious != c.hasPrevious {
				t.Errorf("total=%d next=%v previous=%v, want 7 %v %v", res.Total, res.HasNext, res.HasPrevious, c.hasNext, c.hasPrevious)
			}
		})
	}
}

func TestCursorRoundTrip(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	m := orderMap()
	mixed, err := search.Resolve(s, m, []query.Order[orderField]{
		{Field: byName, Direction: query.Asc},
		{Field: byRank, Direction: query.Desc},
	})
	if err != nil {
		t.Fatal(err)
	}
	nested, err := search.Resolve(s, m, []query.Order[orderField]{{Field: byGroupName, Direction: query.Desc}})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		order []search.OrderBy
		want  []int
	}{
		{"default", nil, []int{7, 6, 5, 4, 3, 2, 1}},
		{"mixed directions", mixed, []int{5, 1, 3, 2, 4, 7, 6}},
		{"nested join", nested, []int{6, 3, 5, 2, 7, 4, 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []int
			var after *string
			for pages := 0; ; pages++ {
				if pages > len(c.want) {
					t.Fatal("the cursor does not advance")
				}
				res, err := search.AdminSearch(t.Context(), pool, s, adminQuery(c.order, query.Page{First: ptr(2), After: after}, search.Cond{}), scanItem)
				if err != nil {
					t.Fatal(err)
				}
				if res.Total != 7 {
					t.Fatalf("total = %d, want 7 on every page", res.Total)
				}
				if res.HasPrevious != (after != nil) {
					t.Errorf("has previous = %v after %v", res.HasPrevious, after != nil)
				}
				got = append(got, ordinals(res.Items)...)
				if !res.HasNext {
					break
				}
				after = &res.EndCursor
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("forward pages = %v, want %v", got, c.want)
			}

			// Backward: the last 3, then the 3 before the first of them, and so on.
			var back [][]int
			var before *string
			for pages := 0; ; pages++ {
				if pages > len(c.want) {
					t.Fatal("the cursor does not advance")
				}
				res, err := search.AdminSearch(t.Context(), pool, s, adminQuery(c.order, query.Page{Last: ptr(3), Before: before}, search.Cond{}), scanItem)
				if err != nil {
					t.Fatal(err)
				}
				if res.HasNext != (before != nil) {
					t.Errorf("has next = %v before %v", res.HasNext, before != nil)
				}
				back = append(back, ordinals(res.Items))
				if !res.HasPrevious {
					break
				}
				before = &res.StartCursor
			}
			var flat []int
			for _, p := range slices.Backward(back) {
				flat = append(flat, p...)
			}
			if !slices.Equal(flat, c.want) {
				t.Errorf("backward pages = %v, want %v when joined", back, c.want)
			}
			if wantLast := c.want[len(c.want)-3:]; !slices.Equal(back[0], wantLast) {
				t.Errorf("last 3 = %v, want %v", back[0], wantLast)
			}
		})
	}

	t.Run("cursor past the end is an empty page with the total", func(t *testing.T) {
		all, err := search.AdminSearch(t.Context(), pool, s, adminQuery(nil, query.Page{Limit: ptr(7)}, search.Cond{}), scanItem)
		if err != nil {
			t.Fatal(err)
		}
		res, err := search.AdminSearch(t.Context(), pool, s, adminQuery(nil, query.Page{First: ptr(2), After: &all.EndCursor}, search.Cond{}), scanItem)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) != 0 || res.Total != 7 || res.HasNext {
			t.Errorf("res = %+v", res)
		}
	})
}

func TestCursorRejections(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	byRankOrder, err := search.Resolve(s, orderMap(), []query.Order[orderField]{{Field: byRank, Direction: query.Asc}})
	if err != nil {
		t.Fatal(err)
	}
	first, err := search.AdminSearch(t.Context(), pool, s, adminQuery(nil, query.Page{First: ptr(2)}, search.Cond{}), scanItem)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		order  []search.OrderBy
		cursor string
	}{
		"not base64":        {nil, "!!!"},
		"another order":     {byRankOrder, first.EndCursor},
		"a plain id cursor": {nil, base64.RawURLEncoding.EncodeToString([]byte("cursor:v1:" + uid(1).String()))},
		"padded base64":     {nil, base64.StdEncoding.EncodeToString([]byte("cursor:v2:{}"))},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cursor := c.cursor
			_, err := search.AdminSearch(t.Context(), pool, s, adminQuery(c.order, query.Page{First: ptr(2), After: &cursor}, search.Cond{}), scanItem)
			wantKind(t, err, errcode.InvalidInput)
		})
	}
}

func TestFilters(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	deleted := search.Eq(colStatus, "deleted")
	cases := []struct {
		name string
		spec *search.Spec
		cond search.Cond
		want []int
	}{
		{"no condition", s, search.Cond{}, []int{7, 6, 5, 4, 3, 2, 1}},
		{"eq", s, search.Eq(colRank, 2), []int{4, 3}},
		{"is null", s, search.IsNull(colNote()), []int{7, 6, 5, 4, 3, 2, 1}},
		{"is null of a filled column", s, search.IsNull(colName), []int{}},
		{"not is null", s, search.Not(search.IsNull(colName)), []int{7, 6, 5, 4, 3, 2, 1}},
		{"match contains", s, search.Match(colName, query.StringFilter{Contains: ptr("an")}), []int{7, 2}},
		{"match case sensitive misses", s, search.Match(colName, query.StringFilter{Contains: ptr("APPLE")}), []int{}},
		{"match icontains", s, search.Match(colName, query.StringFilter{IContains: ptr("APPLE")}), []int{3, 1}},
		{"match wildcard is literal", s, search.Match(colName, query.StringFilter{Contains: ptr("%_")}), []int{5}},
		{"match starts and not ends", s, search.Match(colName, query.StringFilter{StartsWith: ptr("a"), NotEndsWith: ptr("x")}), []int{3, 1}},
		{"and", s, search.And(search.Eq(colRank, 2), search.Eq(colStatus, "active")), []int{3}},
		{"or", s, search.Or(search.Eq(colRank, 5), search.Eq(colRank, 4)), []int{7, 5}},
		{"and drops an empty condition", s, search.And(search.Eq(colRank, 5), search.Cond{}), []int{5}},
		{"not", s, search.Not(search.Or(search.Eq(colRank, 1), search.Eq(colRank, 2))), []int{7, 5, 1}},
		{"exists", s, search.Exists(tags, colItem, search.Eq(colLabel, "red")), []int{3, 1}},
		{"exists without where", s, search.Exists(tags, colItem, search.Cond{}), []int{5, 3, 1}},
		{"not exists", s, search.Not(search.Exists(tags, colItem, search.Cond{})), []int{7, 6, 4, 2}},
		{"exclude", newSpec(t, search.WithExclude(search.Not(deleted))), search.Cond{}, []int{7, 6, 5, 3, 2, 1}},
		{"exclude and condition", newSpec(t, search.WithExclude(search.Not(deleted))), search.Eq(colRank, 2), []int{3}},
		{"value is a bind argument", s, search.Eq(colName, "x' OR '1'='1"), []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.AdminSearch(t.Context(), pool, c.spec, adminQuery(nil, query.Page{Limit: ptr(20)}, c.cond), scanItem)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
			if res.Total != len(c.want) {
				t.Errorf("total = %d, want %d", res.Total, len(c.want))
			}
		})
	}
}

func colNote() schema.Column { return "note" }

func TestCursorIsURLSafe(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	res, err := search.AdminSearch(t.Context(), pool, s, adminQuery(nil, query.Page{First: ptr(3)}, search.Cond{}), scanItem)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{res.StartCursor, res.EndCursor} {
		if c == "" || strings.ContainsAny(c, "+/=") || url.QueryEscape(c) != c {
			t.Errorf("cursor %q is not URL-safe", c)
		}
		if _, err := base64.RawURLEncoding.DecodeString(c); err != nil {
			t.Errorf("cursor %q: %v", c, err)
		}
	}
	// The cursor survives a query string.
	got, err := url.ParseQuery("after=" + res.EndCursor)
	if err != nil {
		t.Fatal(err)
	}
	after := got.Get("after")
	next, err := search.AdminSearch(t.Context(), pool, s, adminQuery(nil, query.Page{First: ptr(3), After: &after}, search.Cond{}), scanItem)
	if err != nil || !slices.Equal(ordinals(next.Items), []int{4, 3, 2}) {
		t.Fatalf("next = %v, %v", ordinals(next.Items), err)
	}
}

func TestScopedSearch(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	scope := func(n int) entity.RuntimeID { return entity.RuntimeID{Type: ownerEntity, UUID: uid(100 + n)} }
	cases := []struct {
		name   string
		scopes []entity.RuntimeID
		cond   search.Cond
		want   []int
	}{
		{"one scope", []entity.RuntimeID{scope(1)}, search.Cond{}, []int{5, 2, 1}},
		{"two scopes", []entity.RuntimeID{scope(1), scope(3)}, search.Cond{}, []int{7, 6, 5, 2, 1}},
		{"scope with a condition", []entity.RuntimeID{scope(1), scope(2)}, search.Eq(colRank, 2), []int{4, 3}},
		{"unknown owner", []entity.RuntimeID{scope(9)}, search.Cond{}, []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.ScopedSearch(t.Context(), pool, s, c.scopes, adminQuery(nil, query.Page{}, c.cond), scanItem)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
			if res.Total != len(c.want) {
				t.Errorf("total = %d, want %d", res.Total, len(c.want))
			}
		})
	}
}

func TestOrderIndexCheck(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)

	t.Run("indexed orders pass", func(t *testing.T) {
		m := orderMap()
		delete(m, byGroupName) // a join order sorts the joined rows
		searchtest.CheckOrderIndexes(t, pool, s, m)
	})

	t.Run("an order without an index fails", func(t *testing.T) {
		m := search.OrderMap[orderField]{byName: search.Col(items, colName), byNote: search.Col(items, colNote())}
		rec := &recorder{TB: t}
		searchtest.CheckOrderIndexes(rec, pool, s, m)
		if len(rec.errors) != 2 {
			t.Fatalf("errors = %d, want 2 (note asc and desc): %v", len(rec.errors), rec.errors)
		}
		for _, e := range rec.errors {
			if !strings.Contains(e, "Seq Scan") || !strings.Contains(e, "search_items") {
				t.Errorf("error = %q", e)
			}
		}
	})
}

// recorder keeps the failures of a check instead of failing the test.
type recorder struct {
	testing.TB
	errors []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}
