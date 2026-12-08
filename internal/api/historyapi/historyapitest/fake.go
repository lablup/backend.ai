// Package historyapitest holds the fake operations the REST and GraphQL tests of the
// transition history use. Only test files import it.
package historyapitest

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
)

// Fake records the input of the last call and answers Page and Err.
type Fake struct {
	Page history.CursorPage
	Err  error

	Admin  *history.SearchInput
	Scoped *history.ScopedSearchInput
}

// AdminSearch records the input.
func (f *Fake) AdminSearch(_ context.Context, in history.SearchInput) (history.CursorPage, error) {
	f.Admin = &in
	return f.Page, f.Err
}

// ScopedSearch records the input.
func (f *Fake) ScopedSearch(_ context.Context, in history.ScopedSearchInput) (history.CursorPage, error) {
	f.Scoped = &in
	return f.Page, f.Err
}

// Items returns n items of one target, the newest first, with the cursors "c1", "c2" and so on.
func Items(n int) []history.Item {
	target := uuid.MustParse("0192f4a0-0000-7000-8000-00000000aaaa")
	actor := uuid.MustParse("0192f4a0-0000-7000-8000-00000000bbbb")
	from, phase := "ready", "apply"
	out := make([]history.Item, n)
	for i := range out {
		out[i] = history.Item{
			Cursor: "c" + string(rune('1'+i)),
			Record: history.Record{
				ID:         entity.NewFieldID[entity.TransitionHistoryKind](uuid.MustParse("0192f4a0-0000-7000-8000-00000000000" + string(rune('1'+i)))),
				TargetType: "domain",
				TargetID:   target,
				Category:   history.CategoryLifecycle,
				FromState:  &from,
				ToState:    "deleted",
				Actor:      &history.Actor{Type: history.ActorUser, ID: actor},
				Phase:      &phase,
				Result:     history.ResultSuccess,
				Attempts:   1,
				CreatedAt:  time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Minute),
				UpdatedAt:  time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Minute),
			},
		}
	}
	return out
}
