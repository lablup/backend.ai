package search_test

import (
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
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

const (
	links schema.Table = "search_links"

	colLinkDomain   schema.Col[uuid.UUID] = "search_links.domain_id"
	colLinkRegistry schema.Col[uuid.UUID] = "search_links.registry_id"
	colLinkNote     schema.Col[string]    = "search_links.note"
)

// seedLinks creates a table whose rows are identified by (domain_id, registry_id), with
// these rows (domain, registry): (2,1) (1,2) (2,3) (1,1) (3,1) (1,3), inserted in this order.
func seedLinks(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `CREATE TABLE search_links (
		domain_id uuid NOT NULL, registry_id uuid NOT NULL, note text NOT NULL DEFAULT '',
		PRIMARY KEY (domain_id, registry_id))`); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][2]int{{2, 1}, {1, 2}, {2, 3}, {1, 1}, {3, 1}, {1, 3}} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_links (domain_id, registry_id) VALUES ($1, $2)`, uid(r[0]), uid(r[1])); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

type link struct{ Domain, Registry int }

type linkScanner struct{}

func (linkScanner) Scan(r search.Row) (link, error) {
	var d, g uuid.UUID
	if err := r.Scan(&d, &g); err != nil {
		return link{}, err
	}
	return link{Domain: ordinal(d), Registry: ordinal(g)}, nil
}

func ordinal(id uuid.UUID) int { return ordinals([]item{{ID: id}})[0] }

func linkSpec(t *testing.T) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(search.SpecOptions{Table: links, Entity: itemEntity, Key: []schema.AnyCol{colLinkDomain, colLinkRegistry}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func linkQuery(order []search.OrderBy, page query.Page, where search.Cond) search.Query {
	return search.Query{Where: where, Order: order, Page: page, Columns: []schema.AnyCol{colLinkDomain, colLinkRegistry}}
}

func TestRowSpecOrder(t *testing.T) {
	pool := seedLinks(t)
	s := linkSpec(t)
	searcher := search.New(s, linkScanner{})
	byRegistry := func(d query.Direction) []search.OrderBy {
		return []search.OrderBy{{Ref: search.Col(colLinkRegistry), Direction: d}}
	}
	byDomain := func(d query.Direction) []search.OrderBy {
		return []search.OrderBy{{Ref: search.Col(colLinkDomain), Direction: d}}
	}
	cases := []struct {
		name  string
		order []search.OrderBy
		want  []link
	}{
		{"default is the key ascending", nil, []link{{1, 1}, {1, 2}, {1, 3}, {2, 1}, {2, 3}, {3, 1}}},
		{"by a part of the key, the rest breaks ties ascending", byRegistry(query.Asc), []link{{1, 1}, {2, 1}, {3, 1}, {1, 2}, {1, 3}, {2, 3}}},
		{"by a part of the key descending, the rest follows descending", byRegistry(query.Desc), []link{{2, 3}, {1, 3}, {1, 2}, {3, 1}, {2, 1}, {1, 1}}},
		{"by the first key column descending", byDomain(query.Desc), []link{{3, 1}, {2, 3}, {2, 1}, {1, 3}, {1, 2}, {1, 1}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := searcher.Global(t.Context(), pool, linkQuery(c.order, query.Page{Limit: new(20)}, search.Cond{}))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.Items, c.want) {
				t.Errorf("items = %v, want %v", res.Items, c.want)
			}
		})
	}

	t.Run("pages read each row once", func(t *testing.T) {
		var all []link
		for offset := 0; offset < 6; offset += 4 {
			res, err := searcher.Global(t.Context(), pool, linkQuery(byRegistry(query.Asc), query.Page{Limit: new(4), Offset: new(offset)}, search.Cond{}))
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, res.Items...)
		}
		want := []link{{1, 1}, {2, 1}, {3, 1}, {1, 2}, {1, 3}, {2, 3}}
		if !slices.Equal(all, want) {
			t.Errorf("rows = %v, want %v", all, want)
		}
	})

	t.Run("a condition on a key column", func(t *testing.T) {
		res, err := searcher.Global(t.Context(), pool, linkQuery(nil, query.Page{}, search.Eq(colLinkDomain, uid(2))))
		if err != nil {
			t.Fatal(err)
		}
		if want := []link{{2, 1}, {2, 3}}; !slices.Equal(res.Items, want) {
			t.Errorf("items = %v, want %v", res.Items, want)
		}
	})

	t.Run("empty result", func(t *testing.T) {
		res, err := searcher.Global(t.Context(), pool, linkQuery(nil, query.Page{}, search.Eq(colLinkDomain, uid(9))))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) != 0 || res.Total != 0 || res.HasNext {
			t.Errorf("result = %+v, want empty", res)
		}
	})

	t.Run("Exists needs one id column", func(t *testing.T) {
		_, err := searcher.Global(t.Context(), pool, linkQuery(nil, query.Page{}, search.Exists(colTagItem, search.Cond{})))
		wantKind(t, err, errcode.InvalidInput)
	})

	t.Run("the cursor search needs an entity spec", func(t *testing.T) {
		_, err := searcher.GlobalCursor(t.Context(), pool, search.CursorQuery{Columns: []schema.AnyCol{colLinkDomain}})
		if err == nil || err.Error() != search.ErrCursorUnsupported.Error() {
			t.Fatalf("err = %v, want %v", err, search.ErrCursorUnsupported)
		}
	})
}

func TestRowSpecOptions(t *testing.T) {
	cases := []struct {
		name string
		opts search.SpecOptions
		ok   bool
	}{
		{"key", search.SpecOptions{Key: []schema.AnyCol{colLinkDomain}}, true},
		{"composite key", search.SpecOptions{Key: []schema.AnyCol{colLinkDomain, colLinkRegistry}}, true},
		{"empty key", search.SpecOptions{Key: []schema.AnyCol{}}, false},
		{"empty key with id and created at", search.SpecOptions{Key: []schema.AnyCol{}, ID: colLinkDomain, CreatedAt: colLinkRegistry}, true},
		{"key with id", search.SpecOptions{Key: []schema.AnyCol{colLinkDomain}, ID: colLinkRegistry}, false},
		{"key of another table", search.SpecOptions{Key: []schema.AnyCol{colID}}, false},
		{"negative settle window", search.SpecOptions{Key: []schema.AnyCol{colLinkDomain}, Settle: -time.Second}, false},
	}
	t.Run("an empty key is a Spec without a key", func(t *testing.T) {
		_, err := search.NewSpec(search.SpecOptions{Table: links, Entity: itemEntity, Key: []schema.AnyCol{}})
		if err == nil || !strings.Contains(err.Error(), "ID is required") {
			t.Fatalf("err = %v, want the missing id error", err)
		}
	})
	t.Run("an empty key with an id reads the id", func(t *testing.T) {
		spec, err := search.NewSpec(search.SpecOptions{
			Table: links, Entity: itemEntity, Key: []schema.AnyCol{}, ID: colLinkDomain, CreatedAt: colLinkRegistry,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := spec.IDColumn(); got != colLinkDomain {
			t.Fatalf("IDColumn = %v, want the id", got)
		}
	})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := c.opts
			o.Table, o.Entity = links, itemEntity
			_, err := search.NewSpec(o)
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok %v", err, c.ok)
			}
		})
	}
}

func cursorQuery(limit int, after *search.Cursor, where search.Cond) search.CursorQuery {
	return search.CursorQuery{Where: where, After: after, Limit: &limit, Columns: itemColumns()}
}

// walk reads every page of a cursor search and returns the ordinals of each page.
func walk(t *testing.T, pool *pgxpool.Pool, searcher *search.Searcher[item], q search.CursorQuery) [][]int {
	t.Helper()
	var pages [][]int
	var after *search.Cursor
	for range 20 {
		q.After = after
		res, err := searcher.GlobalCursor(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) > 0 {
			pages = append(pages, ordinals(res.Items))
			after = res.Next
		}
		if !res.HasNext {
			return pages
		}
	}
	t.Fatal("the walk does not end")
	return nil
}

func TestCursorWalk(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), itemScanner{})

	// Order created_at DESC, id DESC: 7 6 | 5 | 4 3 | 2 1. Rows 6 and 7, 4 and 3, 2 and 1 share a time.
	cases := []struct {
		limit int
		want  [][]int
	}{
		{1, [][]int{{7}, {6}, {5}, {4}, {3}, {2}, {1}}},
		{2, [][]int{{7, 6}, {5, 4}, {3, 2}, {1}}},
		{3, [][]int{{7, 6, 5}, {4, 3, 2}, {1}}},
		{7, [][]int{{7, 6, 5, 4, 3, 2, 1}}},
		{10, [][]int{{7, 6, 5, 4, 3, 2, 1}}},
	}
	for _, c := range cases {
		got := walk(t, pool, searcher, cursorQuery(c.limit, nil, search.Cond{}))
		if len(got) != len(c.want) {
			t.Errorf("limit %d: pages = %v, want %v", c.limit, got, c.want)
			continue
		}
		for i := range got {
			if !slices.Equal(got[i], c.want[i]) {
				t.Errorf("limit %d: pages = %v, want %v", c.limit, got, c.want)
				break
			}
		}
	}

	t.Run("a condition", func(t *testing.T) {
		got := walk(t, pool, searcher, cursorQuery(2, nil, search.Eq(colStatus, "active")))
		if want := [][]int{{7, 6}, {5, 3}, {2, 1}}; !equalPages(got, want) {
			t.Errorf("pages = %v, want %v", got, want)
		}
	})

	t.Run("a row inserted while reading changes no later page", func(t *testing.T) {
		first, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(3, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		newer := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
		if _, err := pool.Exec(t.Context(), `INSERT INTO search_items (id, group_id, owner_id, name, rank, status, created_at)
			VALUES ($1, $2, $3, 'new', 1, 'active', $4)`, uid(8), uid(1), uid(101), newer); err != nil {
			t.Fatal(err)
		}
		second, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(3, first.Next, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := ordinals(second.Items); !slices.Equal(got, []int{4, 3, 2}) {
			t.Errorf("second page = %v, want [4 3 2]", got)
		}
		fresh, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(3, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := ordinals(fresh.Items); !slices.Equal(got, []int{8, 7, 6}) {
			t.Errorf("fresh first page = %v, want [8 7 6]", got)
		}
	})
}

func equalPages(a, b [][]int) bool {
	return slices.EqualFunc(a, b, func(x, y []int) bool { return slices.Equal(x, y) })
}

func TestCursorPage(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), itemScanner{})

	t.Run("next and has next", func(t *testing.T) {
		res, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(2, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		if !res.HasNext || res.Next == nil || res.Next.ID != uid(6) {
			t.Fatalf("result = %+v, want has next and the cursor of item 6", res)
		}
		last, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(2, &search.Cursor{CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ID: uid(2)}, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := ordinals(last.Items); !slices.Equal(got, []int{1}) || last.HasNext {
			t.Errorf("last page = %v has next %v, want [1] without next", got, last.HasNext)
		}
	})

	t.Run("empty result", func(t *testing.T) {
		res, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(5, nil, search.Eq(colStatus, "none")))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) != 0 || res.Next != nil || res.HasNext {
			t.Errorf("result = %+v, want empty", res)
		}
	})

	t.Run("the cursor of the last row gives an empty page", func(t *testing.T) {
		res, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(5, &search.Cursor{CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ID: uid(1)}, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) != 0 || res.Next != nil || res.HasNext {
			t.Errorf("result = %+v, want empty", res)
		}
	})

	t.Run("scoped", func(t *testing.T) {
		scope := []entity.RuntimeID{{Type: ownerEntity, UUID: uid(101)}}
		res, err := searcher.ScopedCursor(t.Context(), pool, scope, cursorQuery(2, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := ordinals(res.Items); !slices.Equal(got, []int{5, 2}) || !res.HasNext {
			t.Errorf("items = %v has next %v, want [5 2] with next", got, res.HasNext)
		}
		_, err = searcher.ScopedCursor(t.Context(), pool, nil, cursorQuery(2, nil, search.Cond{}))
		if err == nil {
			t.Error("an empty scope list must fail")
		}
	})

	t.Run("bad limits", func(t *testing.T) {
		for _, n := range []int{-1, 0, search.DefaultMaxLimit + 1} {
			_, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(n, nil, search.Cond{}))
			wantKind(t, err, errcode.InvalidInput)
		}
	})
}

func TestCursorSettle(t *testing.T) {
	pool := seed(t)
	window := 10 * time.Minute
	o := baseOptions()
	o.Settle = window
	searcher := search.New(newSpecWith(t, o), itemScanner{})
	t3 := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC) // rows 6 and 7
	read := func(now time.Time) []int {
		t.Helper()
		q := cursorQuery(10, nil, search.Cond{})
		q.Now = now
		res, err := searcher.GlobalCursor(t.Context(), pool, q)
		if err != nil {
			t.Fatal(err)
		}
		return ordinals(res.Items)
	}
	cases := []struct {
		name string
		now  time.Time
		want []int
	}{
		{"inside the window", t3.Add(5 * time.Minute), []int{5, 4, 3, 2, 1}},
		{"just inside the window", t3.Add(window - time.Microsecond), []int{5, 4, 3, 2, 1}},
		{"at the edge of the window", t3.Add(window), []int{7, 6, 5, 4, 3, 2, 1}},
		{"after the window", t3.Add(time.Hour), []int{7, 6, 5, 4, 3, 2, 1}},
		{"before every row", t3.Add(-100 * time.Hour), []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := read(c.now); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
		})
	}

	t.Run("a zero reference time is the time of the call", func(t *testing.T) {
		if got := read(time.Time{}); !slices.Equal(got, []int{7, 6, 5, 4, 3, 2, 1}) {
			t.Errorf("items = %v, want every row", got)
		}
	})
}

func TestCursorParse(t *testing.T) {
	s := newSpec(t)
	c := search.Cursor{CreatedAt: time.Date(2026, 1, 1, 3, 4, 5, 123456000, time.UTC), ID: uid(7)}
	got, err := s.ParseCursor(c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(c.CreatedAt) || got.ID != c.ID {
		t.Errorf("parsed = %+v, want %+v", got, c)
	}
	for _, raw := range []string{"", "!!", "e30", "eyJ2IjoyLCJ0IjoiMjAyNi0wMS0wMVQwMDowMDowMFoiLCJpZCI6IjAwMDAwMDAwLTAwMDAtMDAwMC0wMDAwLTAwMDAwMDAwMDAwNyJ9"} {
		_, err := s.ParseCursor(raw)
		wantKind(t, err, errcode.InvalidInput)
	}
}
