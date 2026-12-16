package historystore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/history/internal/sqlgen"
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
