// Package historyapi is what the REST tag transition-history and the GraphQL resolver of
// the transition history share: the interface of the operations they call, which the
// store implements, and the errors of the conversion of a request.
package historyapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the transition history the API calls.
type Ops interface {
	// AdminSearch reads one page of the records of every target by offset, with the total.
	AdminSearch(ctx context.Context, in history.SearchInput) (query.Result[history.Record], error)
	// ScopedSearch reads one page of the records of one target by offset, with the total.
	ScopedSearch(ctx context.Context, in history.ScopedSearchInput) (query.Result[history.Record], error)
	// AdminCursorSearch reads the records of every target after a cursor.
	AdminCursorSearch(ctx context.Context, in history.CursorSearchInput) (history.CursorPage, error)
	// ScopedCursorSearch reads the records of one target after a cursor.
	ScopedCursorSearch(ctx context.Context, in history.ScopedCursorSearchInput) (history.CursorPage, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(history.TypeOfRecord(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"
