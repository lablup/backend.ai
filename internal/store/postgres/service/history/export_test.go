package historystore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
)

// PageOn runs the search of a page on db, with the records of target only when it is not
// nil, so a test can see the statement the store builds.
func (s *Store) PageOn(ctx context.Context, db search.DB, in history.CursorSearchInput, target *history.Target) (history.CursorPage, error) {
	fixed := search.Cond{}
	if target != nil {
		fixed = targetCond(*target)
	}
	return s.page(ctx, db, in, fixed)
}
