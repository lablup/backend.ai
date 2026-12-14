// Package historyapi is what the REST tag transition-history and the GraphQL resolver of
// the transition history share: the interface of the operations they call, which the
// store implements, and the errors of the conversion of a request.
package historyapi

import (
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
)

// Ops are the operations of the transition history the API calls: the offset and the cursor
// searches of every target (a superadmin or a monitor) and of the targets named.
type Ops interface {
	capability.GlobalOffsetSearcher[history.SearchInput, history.Record]
	capability.ScopedOffsetSearcher[history.Target, history.SearchInput, history.Record]
	capability.GlobalCursorSearcher[history.CursorSearchInput, history.CursorPage]
	capability.ScopedCursorSearcher[history.Target, history.CursorSearchInput, history.CursorPage]
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(history.TypeOfRecord(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"
