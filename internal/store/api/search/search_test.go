package search_test

import (
	"errors"
	"fmt"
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
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// The tables of the tests are temporary tables of the entity "item", not of the real schema.
const (
	items  schema.Table = "search_items"
	groups schema.Table = "search_groups"
	tags   schema.Table = "search_tags"

	colID        schema.Col[uuid.UUID]     = "search_items.id"
	colName      schema.Col[string]        = "search_items.name"
	colRank      schema.Col[int]           = "search_items.rank"
	colStatus    schema.Col[string]        = "search_items.status"
	colOwner     schema.Col[uuid.UUID]     = "search_items.owner_id"
	colGroup     schema.Col[uuid.UUID]     = "search_items.group_id"
	colCreated   schema.Col[time.Time]     = "search_items.created_at"
	colOwnerID   schema.Col[entity.UserID] = "search_items.owner_id"
	colNote      schema.Col[string]        = "search_items.note"
	colNotePtr   schema.Col[*string]       = "search_items.note"
	colNoteAny   schema.Col[any]           = "search_items.note"
	colTagItem   schema.Col[uuid.UUID]     = "search_tags.item_id"
	colLabel     schema.Col[string]        = "search_tags.label"
	colGroupID   schema.Col[uuid.UUID]     = "search_groups.id"
	colGroupName schema.Col[string]        = "search_groups.name"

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
		byCreated:   search.Col(colCreated),
		byName:      search.Col(colName),
		byRank:      search.Col(colRank),
		byGroupName: search.Col(colGroupName),
		byNote:      search.Col(colNote),
	}
}

// baseOptions are the options of the Spec of the item table.
func baseOptions() search.SpecOptions {
	return search.SpecOptions{
		Table:     items,
		Entity:    itemEntity,
		ID:        colID,
		CreatedAt: colCreated,
		Scopes:    map[entity.Type]schema.AnyCol{ownerEntity: colOwner},
		Joins:     []search.Join{{Local: colGroup, Remote: colGroupID}},
	}
}

func newSpec(t testing.TB) *search.Spec {
	t.Helper()
	return newSpecWith(t, baseOptions())
}

// newSpecWith returns the Spec of o. Start o from baseOptions.
func newSpecWith(t testing.TB, o search.SpecOptions) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(o)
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

type itemScanner struct{}

func (itemScanner) Scan(r search.Row) (item, error) {
	var it item
	err := r.Scan(&it.ID, &it.Name, &it.Rank)
	return it, err
}

func itemColumns() []schema.AnyCol { return []schema.AnyCol{colID, colName, colRank} }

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

func globalQuery(order []search.OrderBy, page query.Page, where search.Cond) search.Query {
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
			res, err := search.New(s, itemScanner{}).Global(t.Context(), pool, globalQuery(c.order, query.Page{Limit: new(20)}, search.Cond{}))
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
		{"first page", query.Page{Limit: new(3)}, []int{7, 6, 5}, true, false},
		{"middle page", query.Page{Limit: new(3), Offset: new(3)}, []int{4, 3, 2}, true, true},
		{"last page", query.Page{Limit: new(3), Offset: new(6)}, []int{1}, false, true},
		{"exact end", query.Page{Limit: new(7)}, []int{7, 6, 5, 4, 3, 2, 1}, false, false},
		{"offset past the end keeps the total", query.Page{Limit: new(3), Offset: new(50)}, []int{}, false, true},
		{"limit zero", query.Page{Limit: new(0)}, []int{}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.New(s, itemScanner{}).Global(t.Context(), pool, globalQuery(nil, c.page, search.Cond{}))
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

func TestNoMatchingRow(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	res, err := search.New(s, itemScanner{}).Global(t.Context(), pool, globalQuery(nil, query.Page{}, search.Match(colName, query.StringFilter{Contains: new("zzz")})))
	if err != nil {
		t.Fatal(err)
	}
	if res.Items == nil || len(res.Items) != 0 || res.Total != 0 || res.HasNext || res.HasPrevious {
		t.Errorf("result = %+v, want an empty non-nil page with total 0 and no neighbor", res)
	}
}

func TestNullableOrderPutsNullsLast(t *testing.T) {
	pool := seed(t)
	ctx := t.Context()
	for n, note := range map[int]string{1: "b", 3: "a", 5: "b"} {
		if _, err := pool.Exec(ctx, `UPDATE search_items SET note = $2 WHERE id = $1`, uid(n), note); err != nil {
			t.Fatal(err)
		}
	}
	s := newSpec(t)
	note := search.NullableCol(colNote)
	cases := []struct {
		name string
		dir  query.Direction
		want []int
	}{
		// Rows 1 and 5 tie on "b" and the NULL rows 2, 4, 6 and 7 tie on NULL: the id decides.
		{"asc", query.Asc, []int{3, 1, 5, 2, 4, 6, 7}},
		{"desc", query.Desc, []int{5, 1, 3, 7, 6, 4, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := globalQuery([]search.OrderBy{{Ref: note, Direction: c.dir}}, query.Page{Limit: new(20)}, search.Cond{})
			stmt, err := s.Statement(q)
			if err != nil {
				t.Fatal(err)
			}
			sql := stmt.SQL
			if !strings.Contains(sql, `"search_items"."note" `+map[query.Direction]string{query.Asc: "ASC", query.Desc: "DESC"}[c.dir]+` NULLS LAST, "search_items"."id"`) {
				t.Errorf("order clause: %s", sql)
			}
			res, err := search.New(s, itemScanner{}).Global(ctx, pool, q)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("order = %v, want %v", got, c.want)
			}
			paged, err := search.New(s, itemScanner{}).Global(ctx, pool, globalQuery(q.Order, query.Page{Limit: new(3), Offset: new(2)}, search.Cond{}))
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(paged.Items); !slices.Equal(got, c.want[2:5]) {
				t.Errorf("offset page = %v, want %v", got, c.want[2:5])
			}
		})
	}
}

func TestDefaultLimitIsTen(t *testing.T) {
	s := newSpec(t)
	stmt, err := s.Statement(search.Query{Columns: itemColumns()})
	if err != nil {
		t.Fatal(err)
	}
	args := stmt.Args
	if got := args[len(args)-1]; got != query.DefaultLimit+1 {
		t.Fatalf("limit argument = %v, want %d (the default limit and one more row to tell a next page)", got, query.DefaultLimit+1)
	}
}

func TestFilters(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t1, t3 := t0.Add(time.Hour), t0.Add(3*time.Hour)
	deleted := search.Eq(colStatus, "deleted")
	excluding := baseOptions()
	excluding.Exclude = search.Not(deleted)
	cases := []struct {
		name string
		spec *search.Spec
		cond search.Cond
		want []int
	}{
		{"no condition", s, search.Cond{}, []int{7, 6, 5, 4, 3, 2, 1}},
		{"eq", s, search.Eq(colRank, 2), []int{4, 3}},
		{"is null", s, search.IsNull(colNote), []int{7, 6, 5, 4, 3, 2, 1}},
		{"is null of a filled column", s, search.IsNull(colName), []int{}},
		{"not is null", s, search.Not(search.IsNull(colName)), []int{7, 6, 5, 4, 3, 2, 1}},
		{"match contains", s, search.Match(colName, query.StringFilter{Contains: new("an")}), []int{7, 2}},
		{"match case sensitive misses", s, search.Match(colName, query.StringFilter{Contains: new("APPLE")}), []int{}},
		{"match icontains", s, search.Match(colName, query.StringFilter{IContains: new("APPLE")}), []int{3, 1}},
		{"match wildcard is literal", s, search.Match(colName, query.StringFilter{Contains: new("%_")}), []int{5}},
		{"match starts and not ends", s, search.Match(colName, query.StringFilter{StartsWith: new("a"), NotEndsWith: new("x")}), []int{3, 1}},
		{"time after is exclusive", s, search.Time(colCreated, query.TimeFilter{After: &t0}), []int{7, 6, 5, 4, 3}},
		{"time before is exclusive", s, search.Time(colCreated, query.TimeFilter{Before: &t1}), []int{2, 1}},
		{"time between", s, search.Time(colCreated, query.TimeFilter{After: &t0, Before: &t3}), []int{5, 4, 3}},
		{"time equals", s, search.Time(colCreated, query.TimeFilter{Equals: &t3}), []int{7, 6}},
		{"time not equals", s, search.Time(colCreated, query.TimeFilter{NotEquals: &t3}), []int{5, 4, 3, 2, 1}},
		{"and", s, search.And(search.Eq(colRank, 2), search.Eq(colStatus, "active")), []int{3}},
		{"or", s, search.Or(search.Eq(colRank, 5), search.Eq(colRank, 4)), []int{7, 5}},
		{"and drops an empty condition", s, search.And(search.Eq(colRank, 5), search.Cond{}), []int{5}},
		{"not", s, search.Not(search.Or(search.Eq(colRank, 1), search.Eq(colRank, 2))), []int{7, 5, 1}},
		{"exists", s, search.Exists(colTagItem, search.Eq(colLabel, "red")), []int{3, 1}},
		{"exists without where", s, search.Exists(colTagItem, search.Cond{}), []int{5, 3, 1}},
		{"not exists", s, search.Not(search.Exists(colTagItem, search.Cond{})), []int{7, 6, 4, 2}},
		{"exclude", newSpecWith(t, excluding), search.Cond{}, []int{7, 6, 5, 3, 2, 1}},
		{"exclude and condition", newSpecWith(t, excluding), search.Eq(colRank, 2), []int{3}},
		{"value is a bind argument", s, search.Eq(colName, "x' OR '1'='1"), []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := search.New(c.spec, itemScanner{}).Global(t.Context(), pool, globalQuery(nil, query.Page{Limit: new(20)}, c.cond))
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

// A typed id is a bind argument like any other value.
func TestEqWithATypedID(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	owner := entity.NewID[entity.UserKind](uid(101))
	res, err := search.New(s, itemScanner{}).Global(t.Context(), pool, globalQuery(nil, query.Page{Limit: new(20)}, search.Eq(colOwnerID, owner)))
	if err != nil {
		t.Fatal(err)
	}
	if got := ordinals(res.Items); !slices.Equal(got, []int{5, 2, 1}) {
		t.Errorf("items = %v, want [5 2 1]", got)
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
			res, err := search.New(s, itemScanner{}).Scoped(t.Context(), pool, c.scopes, globalQuery(nil, query.Page{}, c.cond))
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
		delete(m, byNote)      // note has no index
		searchtest.CheckOrderIndexes(t, pool, s, m)
	})

	t.Run("an order without an index fails", func(t *testing.T) {
		m := orderMap()
		delete(m, byCreated)
		delete(m, byRank)
		delete(m, byGroupName)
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
