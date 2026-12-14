// Package historyapitest holds the fake operations the REST and GraphQL tests of the
// transition history use. Only test files import it.
package historyapitest

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Fake records the input of the last call and answers Page and Err.
type Fake struct {
	Page history.CursorPage
	Err  error

	Global *history.CursorSearchInput
	Scoped *history.CursorSearchInput
	// Targets are the targets of the last scoped search.
	Targets []history.Target

	// Offset is the answer of the offset searches, and OffsetGlobal and OffsetScoped their input.
	Offset       query.Result[history.Record]
	OffsetGlobal *history.SearchInput
	OffsetScoped *history.SearchInput
}

// GlobalSearch records the input.
func (f *Fake) GlobalSearch(_ context.Context, in history.SearchInput) (query.Result[history.Record], error) {
	f.OffsetGlobal = &in
	return f.Offset, f.Err
}

// ScopedSearch records the targets and the input.
func (f *Fake) ScopedSearch(_ context.Context, targets []history.Target, in history.SearchInput) (query.Result[history.Record], error) {
	f.Targets, f.OffsetScoped = targets, &in
	return f.Offset, f.Err
}

// GlobalCursorSearch records the input.
func (f *Fake) GlobalCursorSearch(_ context.Context, in history.CursorSearchInput) (history.CursorPage, error) {
	f.Global = &in
	return f.Page, f.Err
}

// ScopedCursorSearch records the targets and the input.
func (f *Fake) ScopedCursorSearch(_ context.Context, targets []history.Target, in history.CursorSearchInput) (history.CursorPage, error) {
	f.Targets, f.Scoped = targets, &in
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
				Category:   history.CategoryState,
				FromState:  &from,
				ToState:    "deleted",
				ActorType:  history.ActorUser,
				ActorID:    &actor,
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
