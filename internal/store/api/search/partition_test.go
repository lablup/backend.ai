package search_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

type ownedItem struct {
	item
	Owner entity.UserID
}

type ownedItemScanner struct{}

func (ownedItemScanner) Scan(r search.Row) (ownedItem, error) {
	var it ownedItem
	err := r.Scan(&it.ID, &it.Name, &it.Rank, &it.Owner)
	return it, err
}

// itemOwner names the owner of an item.
type itemOwner struct{}

func (itemOwner) ParentOf(it ownedItem) entity.UserID { return it.Owner }

func ownerOf(n int) entity.UserID { return entity.NewID[entity.UserKind](uid(100 + n)) }

func ownedColumns() []schema.AnyCol { return []schema.AnyCol{colID, colName, colRank, colOwnerID} }

func ownedOrdinals(its []ownedItem) []int {
	out := make([]item, len(its))
	for i, it := range its {
		out[i] = it.item
	}
	return ordinals(out)
}

// partitionOf runs a search over the owners 1, 2, 3 (and the owner 4 that has no item).
func partitionOf(t *testing.T, db search.DB, searcher *search.Searcher[ownedItem], q search.Query) map[entity.UserID]query.Result[ownedItem] {
	t.Helper()
	q.Columns = ownedColumns()
	res, err := search.Partitioned(t.Context(), searcher, db, search.Partition[ownedItem, entity.UserID]{
		Parents:   []entity.UserID{ownerOf(1), ownerOf(2), ownerOf(3), ownerOf(4)},
		Column:    colOwnerID,
		Query:     q,
		ParentKey: itemOwner{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPartitionedReadsEachParentOnItsOwn(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), ownedItemScanner{})
	cases := []struct {
		name  string
		page  query.Page
		where search.Cond
		want  map[int]struct {
			items            []int
			total            int
			next, hasPrevius bool
		}
	}{
		{
			name: "default order and page",
			page: query.Page{},
			want: map[int]struct {
				items            []int
				total            int
				next, hasPrevius bool
			}{1: {[]int{5, 2, 1}, 3, false, false}, 2: {[]int{4, 3}, 2, false, false}, 3: {[]int{7, 6}, 2, false, false}},
		},
		{
			name: "a page of two for each parent",
			page: query.Page{Limit: new(2)},
			want: map[int]struct {
				items            []int
				total            int
				next, hasPrevius bool
			}{1: {[]int{5, 2}, 3, true, false}, 2: {[]int{4, 3}, 2, false, false}, 3: {[]int{7, 6}, 2, false, false}},
		},
		{
			name: "second page of two",
			page: query.Page{Limit: new(2), Offset: new(2)},
			want: map[int]struct {
				items            []int
				total            int
				next, hasPrevius bool
			}{1: {[]int{1}, 3, false, true}, 2: {[]int{}, 2, false, true}, 3: {[]int{}, 2, false, true}},
		},
		{
			name:  "the filter applies to each parent and to its total",
			page:  query.Page{Limit: new(5)},
			where: search.Match(colName, query.StringFilter{Contains: new("a")}),
			want: map[int]struct {
				items            []int
				total            int
				next, hasPrevius bool
			}{1: {[]int{2, 1}, 2, false, false}, 2: {[]int{3}, 1, false, false}, 3: {[]int{7}, 1, false, false}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := partitionOf(t, pool, searcher, search.Query{Where: c.where, Page: c.page})
			for owner, want := range c.want {
				got := res[ownerOf(owner)]
				if !slices.Equal(ownedOrdinals(got.Items), want.items) || (len(want.items) == 0 && len(got.Items) != 0) {
					t.Errorf("owner %d: items = %v, want %v", owner, ownedOrdinals(got.Items), want.items)
				}
				if got.Total != want.total || got.HasNext != want.next || got.HasPrevious != want.hasPrevius {
					t.Errorf("owner %d: total %d next %v previous %v, want %d %v %v", owner, got.Total, got.HasNext, got.HasPrevious, want.total, want.next, want.hasPrevius)
				}
			}
			if got := res[ownerOf(4)]; len(got.Items) != 0 || got.Total != 0 {
				t.Errorf("a parent with no row = %+v, want an empty page", got)
			}
		})
	}
}

func TestPartitionedOrderBreaksTiesByTheKey(t *testing.T) {
	pool := seed(t)
	s := newSpec(t)
	searcher := search.New(s, ownedItemScanner{})
	order, err := search.Resolve(s, orderMap(), []query.Order[orderField]{{Field: byRank, Direction: query.Asc}})
	if err != nil {
		t.Fatal(err)
	}
	res := partitionOf(t, pool, searcher, search.Query{Order: order, Page: query.Page{Limit: new(2)}})
	// rank: 1 3 / 2 2 / 1 4 for o1, o2, o3 (items 1, 2, 5 and 3, 4 and 6, 7).
	if got := ownedOrdinals(res[ownerOf(1)].Items); !slices.Equal(got, []int{2, 1}) {
		t.Errorf("owner 1 = %v, want [2 1]", got)
	}
	if got := ownedOrdinals(res[ownerOf(3)].Items); !slices.Equal(got, []int{6, 7}) {
		t.Errorf("owner 3 = %v, want [6 7]", got)
	}
}

func TestPartitionedReadsOnlyWhatTheCallerAsks(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), ownedItemScanner{})
	t.Run("one statement for all the parents", func(t *testing.T) {
		db := &statements{DB: pool}
		partitionOf(t, db, searcher, search.Query{Page: query.Page{Limit: new(2)}})
		if len(db.sql) != 1 || !strings.Contains(db.sql[0], "PARTITION BY") {
			t.Errorf("statements = %q, want one partitioned read", db.sql)
		}
	})
	t.Run("total only reads no row", func(t *testing.T) {
		db := &statements{DB: pool}
		res := partitionOf(t, db, searcher, search.Query{Page: query.Page{Limit: new(2)}, Skip: query.Skip{Items: true}})
		if len(db.sql) != 1 || !counts(db.sql[0]) || strings.Contains(db.sql[0], "ORDER BY") {
			t.Errorf("statements = %q, want one grouped count", db.sql)
		}
		if got := res[ownerOf(1)]; got.Total != 3 || !got.HasNext || len(got.Items) != 0 {
			t.Errorf("owner 1 = %+v, want total 3, next, no item", got)
		}
	})
	t.Run("items only reads no count", func(t *testing.T) {
		db := &statements{DB: pool}
		res := partitionOf(t, db, searcher, search.Query{Page: query.Page{Limit: new(2)}, Skip: query.Skip{Total: true}})
		if len(db.sql) != 1 || counts(db.sql[0]) {
			t.Errorf("statements = %q, want one read with no count", db.sql)
		}
		if got := ownedOrdinals(res[ownerOf(1)].Items); !slices.Equal(got, []int{5, 2}) || !res[ownerOf(1)].HasNext {
			t.Errorf("owner 1 = %v, want [5 2] and a next page", got)
		}
	})
	t.Run("neither runs no statement", func(t *testing.T) {
		db := &statements{DB: pool}
		res := partitionOf(t, db, searcher, search.Query{Skip: query.Skip{Total: true, Items: true}})
		if len(db.sql) != 0 || len(res) != 0 {
			t.Errorf("statements = %q, result = %v, want none", db.sql, res)
		}
	})
}

func TestInMatchesTheListedIDs(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), ownedItemScanner{})
	cases := map[string]struct {
		owners []entity.UserID
		want   []int
	}{
		"two owners": {[]entity.UserID{ownerOf(1), ownerOf(3)}, []int{7, 6, 5, 2, 1}},
		"no owner":   {nil, []int{}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			q := search.Query{Where: search.In(colOwnerID, c.owners), Page: query.Page{Limit: new(20)}, Columns: ownedColumns()}
			res, err := searcher.Global(t.Context(), pool, q)
			if err != nil {
				t.Fatal(err)
			}
			if got := ownedOrdinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPartitionedRejectsABadRequest(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), ownedItemScanner{})
	_, err := search.Partitioned(t.Context(), searcher, pool, search.Partition[ownedItem, entity.UserID]{
		Parents:   []entity.UserID{ownerOf(1)},
		Column:    colOwnerID,
		Query:     search.Query{Columns: ownedColumns(), Page: query.Page{Limit: new(1000)}},
		ParentKey: itemOwner{},
	})
	wantKind(t, err, errcode.InvalidInput)
	_, err = search.Partitioned(t.Context(), searcher, pool, search.Partition[ownedItem, entity.UserID]{
		Parents:   []entity.UserID{ownerOf(1)},
		Column:    colOwnerID,
		Query:     search.Query{Columns: ownedColumns(), Where: search.Or()},
		ParentKey: itemOwner{},
	})
	wantKind(t, err, errcode.InvalidInput)
}

func TestPartitionedRejectsABadFilterWhateverIsSkipped(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), ownedItemScanner{})
	cases := []struct {
		name    string
		parents []entity.UserID
		skip    query.Skip
	}{
		{"no parents", nil, query.Skip{}},
		{"both skipped", []entity.UserID{ownerOf(1)}, query.Skip{Total: true, Items: true}},
		{"no parents and both skipped", nil, query.Skip{Total: true, Items: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := search.Partitioned(t.Context(), searcher, pool, search.Partition[ownedItem, entity.UserID]{
				Parents:   c.parents,
				Column:    colOwnerID,
				Query:     search.Query{Columns: ownedColumns(), Where: search.Or(), Skip: c.skip},
				ParentKey: itemOwner{},
			})
			wantKind(t, err, errcode.InvalidInput)
		})
	}
}
