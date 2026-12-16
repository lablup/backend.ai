package historystore

import (
	"context"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/history/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// PageOn runs the search of a page on db, with the records of target only when it is not
// nil, so a test can see the statement the store builds.
func (s *Store) PageOn(ctx context.Context, db sqlgen.DBTX, in history.CursorSearchInput, target *history.Target) (history.CursorPage, error) {
	var targets []history.Target
	if target != nil {
		targets = []history.Target{*target}
	}
	return s.page(ctx, db, in, targets)
}

// MergeCursors orders the cursors of both tables as a page with skipped items does.
func MergeCursors(cursors []search.Cursor) []search.Cursor {
	placed := make([]placedItem, len(cursors))
	for i, c := range cursors {
		placed[i] = placedItem{at: c}
	}
	slices.SortStableFunc(placed, func(a, b placedItem) int { return newerCursor(a.at, b.at) })
	out := make([]search.Cursor, len(placed))
	for i, p := range placed {
		out[i] = p.at
	}
	return out
}

// Tables returns the tables the category condition of f can match.
func Tables(f history.Filter) (main, obs bool) { return tables(f) }
