package search_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// statements keeps the SQL of every statement a search runs.
type statements struct {
	search.DB
	sql []string
}

func (s *statements) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	s.sql = append(s.sql, sql)
	return s.DB.Query(ctx, sql, args...)
}

func (s *statements) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	s.sql = append(s.sql, sql)
	return s.DB.QueryRow(ctx, sql, args...)
}

func counts(sql string) bool { return strings.Contains(sql, "count(*)") }

func TestOffsetSearchSkipsWhatTheCallerDoesNotRead(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), itemScanner{})
	pages := map[string]query.Page{
		"first page":    {Limit: new(3)},
		"middle page":   {Limit: new(3), Offset: new(3)},
		"past the end":  {Limit: new(3), Offset: new(50)},
		"holds all":     {},
		"exact the end": {Limit: new(4), Offset: new(3)},
	}
	for name, page := range pages {
		full, err := searcher.Global(t.Context(), pool, globalQuery(nil, page, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		t.Run(name+"/total only", func(t *testing.T) {
			db := &statements{DB: pool}
			q := globalQuery(nil, page, search.Cond{})
			q.Skip = query.Skip{Items: true}
			res, err := searcher.Global(t.Context(), db, q)
			if err != nil {
				t.Fatal(err)
			}
			if len(db.sql) != 1 || !counts(db.sql[0]) || strings.Contains(db.sql[0], "ORDER BY") {
				t.Errorf("statements = %q, want one count and no row read", db.sql)
			}
			if res.Total != full.Total || res.HasNext != full.HasNext || res.HasPrevious != full.HasPrevious || len(res.Items) != 0 {
				t.Errorf("result = %+v, want the total, next and previous of %+v with no item", res, full)
			}
		})
		t.Run(name+"/items only", func(t *testing.T) {
			db := &statements{DB: pool}
			q := globalQuery(nil, page, search.Cond{})
			q.Skip = query.Skip{Total: true}
			res, err := searcher.Global(t.Context(), db, q)
			if err != nil {
				t.Fatal(err)
			}
			if len(db.sql) != 1 || counts(db.sql[0]) {
				t.Errorf("statements = %q, want one row read and no count", db.sql)
			}
			if !slices.Equal(ordinals(res.Items), ordinals(full.Items)) || res.HasNext != full.HasNext || res.HasPrevious != full.HasPrevious {
				t.Errorf("result = %+v, want the rows of %+v", res, full)
			}
		})
		t.Run(name+"/both", func(t *testing.T) {
			db := &statements{DB: pool}
			res, err := searcher.Global(t.Context(), db, globalQuery(nil, page, search.Cond{}))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ordinals(res.Items), ordinals(full.Items)) || res.Total != full.Total {
				t.Errorf("result = %+v, want %+v", res, full)
			}
			if len(db.sql) > 2 || !counts(db.sql[0]) {
				t.Errorf("statements = %q, want the rows with the count in them", db.sql)
			}
		})
	}
}

func TestOffsetSearchThatSkipsEverythingRunsNothing(t *testing.T) {
	pool := seed(t)
	db := &statements{DB: pool}
	q := globalQuery(nil, query.Page{Limit: new(3)}, search.Cond{})
	q.Skip = query.Skip{Total: true, Items: true}
	res, err := search.New(newSpec(t), itemScanner{}).Global(t.Context(), db, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(db.sql) != 0 || res.Items == nil || len(res.Items) != 0 {
		t.Errorf("statements = %q, result = %+v, want none and an empty page", db.sql, res)
	}
}

func TestSkippedSearchStillRejectsABadRequest(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), itemScanner{})
	q := globalQuery(nil, query.Page{Limit: new(search.DefaultMaxLimit + 1)}, search.Cond{})
	q.Skip = query.Skip{Total: true, Items: true}
	_, err := searcher.Global(t.Context(), pool, q)
	wantKind(t, err, errcode.InvalidInput)
}

func TestCursorSearchSkipsWhatTheCallerDoesNotRead(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), itemScanner{})
	for _, limit := range []int{2, 3, 7, 20} {
		full, err := searcher.GlobalCursor(t.Context(), pool, cursorQuery(limit, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		t.Run("cursors only", func(t *testing.T) {
			db := &statements{DB: pool}
			q := cursorQuery(limit, nil, search.Cond{})
			q.Skip = query.Skip{Items: true}
			res, err := searcher.GlobalCursor(t.Context(), db, q)
			if err != nil {
				t.Fatal(err)
			}
			if len(db.sql) != 1 || strings.Contains(db.sql[0], "name") || strings.Contains(db.sql[0], "rank") {
				t.Errorf("statements = %q, want one read of the cursor columns", db.sql)
			}
			if len(res.Items) != 0 || !slices.Equal(res.Cursors, full.Cursors) || res.HasNext != full.HasNext || res.Next == nil || *res.Next != *full.Next {
				t.Errorf("result = %+v, want the cursors of %+v and no item", res, full)
			}
		})
		t.Run("rows only", func(t *testing.T) {
			q := cursorQuery(limit, nil, search.Cond{})
			q.Skip = query.Skip{Cursors: true}
			res, err := searcher.GlobalCursor(t.Context(), pool, q)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ordinals(res.Items), ordinals(full.Items)) {
				t.Errorf("items = %v, want %v", ordinals(res.Items), ordinals(full.Items))
			}
			if res.HasNext != full.HasNext {
				t.Errorf("has next = %v, want %v: Cursors alone does not reduce the read", res.HasNext, full.HasNext)
			}
		})
	}
}

func TestCursorSearchThatSkipsEverythingRunsNothing(t *testing.T) {
	pool := seed(t)
	db := &statements{DB: pool}
	q := cursorQuery(3, nil, search.Cond{})
	q.Skip = query.Skip{Items: true, Cursors: true}
	res, err := search.New(newSpec(t), itemScanner{}).GlobalCursor(t.Context(), db, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(db.sql) != 0 || len(res.Items) != 0 || res.HasNext {
		t.Errorf("statements = %q, result = %+v, want none and an empty result", db.sql, res)
	}
}

func TestScopedSearchesSkipWhatTheCallerDoesNotRead(t *testing.T) {
	pool := seed(t)
	searcher := search.New(newSpec(t), itemScanner{})
	scope := []entity.RuntimeID{{Type: ownerEntity, UUID: uid(101)}}
	t.Run("offset, total only", func(t *testing.T) {
		full, err := searcher.Scoped(t.Context(), pool, scope, globalQuery(nil, query.Page{Limit: new(2)}, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		db := &statements{DB: pool}
		q := globalQuery(nil, query.Page{Limit: new(2)}, search.Cond{})
		q.Skip = query.Skip{Items: true}
		res, err := searcher.Scoped(t.Context(), db, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(db.sql) != 1 || !counts(db.sql[0]) || len(res.Items) != 0 || res.Total != full.Total || res.HasNext != full.HasNext {
			t.Errorf("statements = %q, result = %+v, want one count of %+v", db.sql, res, full)
		}
	})
	t.Run("offset, rows only", func(t *testing.T) {
		db := &statements{DB: pool}
		q := globalQuery(nil, query.Page{Limit: new(2)}, search.Cond{})
		q.Skip = query.Skip{Total: true}
		res, err := searcher.Scoped(t.Context(), db, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(db.sql) != 1 || counts(db.sql[0]) || !slices.Equal(ordinals(res.Items), []int{5, 2}) {
			t.Errorf("statements = %q, items = %v, want one read of [5 2] with no count", db.sql, ordinals(res.Items))
		}
	})
	t.Run("offset, nothing", func(t *testing.T) {
		db := &statements{DB: pool}
		q := globalQuery(nil, query.Page{Limit: new(2)}, search.Cond{})
		q.Skip = query.Skip{Total: true, Items: true}
		if _, err := searcher.Scoped(t.Context(), db, scope, q); err != nil || len(db.sql) != 0 {
			t.Errorf("statements = %q, err = %v, want none", db.sql, err)
		}
	})
	t.Run("cursor, cursors only", func(t *testing.T) {
		full, err := searcher.ScopedCursor(t.Context(), pool, scope, cursorQuery(2, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		db := &statements{DB: pool}
		q := cursorQuery(2, nil, search.Cond{})
		q.Skip = query.Skip{Items: true}
		res, err := searcher.ScopedCursor(t.Context(), db, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(db.sql) != 1 || len(res.Items) != 0 || !slices.Equal(res.Cursors, full.Cursors) || res.HasNext != full.HasNext {
			t.Errorf("statements = %q, result = %+v, want the cursors of %+v", db.sql, res, full)
		}
	})
	t.Run("cursor, rows only", func(t *testing.T) {
		full, err := searcher.ScopedCursor(t.Context(), pool, scope, cursorQuery(2, nil, search.Cond{}))
		if err != nil {
			t.Fatal(err)
		}
		q := cursorQuery(2, nil, search.Cond{})
		q.Skip = query.Skip{Cursors: true}
		res, err := searcher.ScopedCursor(t.Context(), pool, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ordinals(res.Items), ordinals(full.Items)) || res.HasNext != full.HasNext {
			t.Errorf("items = %v has next %v, want %v %v", ordinals(res.Items), res.HasNext, ordinals(full.Items), full.HasNext)
		}
	})
	t.Run("cursor, nothing", func(t *testing.T) {
		db := &statements{DB: pool}
		q := cursorQuery(2, nil, search.Cond{})
		q.Skip = query.Skip{Items: true, Cursors: true}
		if _, err := searcher.ScopedCursor(t.Context(), db, scope, q); err != nil || len(db.sql) != 0 {
			t.Errorf("statements = %q, err = %v, want none", db.sql, err)
		}
	})
}
