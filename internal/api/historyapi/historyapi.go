// Package historyapi is what the REST tag transition-history and the GraphQL resolver of
// the transition history share: the interface of the operations they call, which the
// store implements, and the errors of the conversion of a request.
package historyapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
)

// Ops are the operations of the transition history the API calls.
type Ops interface {
	// AdminSearch reads the records of every target after a cursor.
	AdminSearch(ctx context.Context, in history.SearchInput) (history.CursorPage, error)
	// ScopedSearch reads the records of one target after a cursor.
	ScopedSearch(ctx context.Context, in history.ScopedSearchInput) (history.CursorPage, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(history.TypeOfRecord(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"
