// Package loginhistoryapi holds the operations of the login history the REST handler and the
// GraphQL resolver call.
package loginhistoryapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the login history the API calls: the offset and the cursor
// searches of every user (a superadmin, a monitor, or a role with the global READ of the
// history), the search of the users named and of the acting user, and the aggregate.
type Ops interface {
	// GlobalSearch reads one page of the history of every user by offset.
	GlobalSearch(ctx context.Context, in loginhistory.SearchInput) (query.Result[loginhistory.LoginHistory], error)
	// GlobalCursorSearch reads one page of the history of every user after a cursor.
	GlobalCursorSearch(ctx context.Context, in loginhistory.CursorSearchInput) (loginhistory.CursorPage, error)
	// ScopedSearch reads one page of the history of the users of in.
	ScopedSearch(ctx context.Context, in loginhistory.ScopedSearchInput) (query.Result[loginhistory.LoginHistory], error)
	// MySearch reads one page of the history of the acting user.
	MySearch(ctx context.Context, in loginhistory.SearchInput) (query.Result[loginhistory.LoginHistory], error)
	// GlobalAggregate counts the rows in total and for each group.
	GlobalAggregate(ctx context.Context, in loginhistory.AggregateInput) (query.AggregateResult, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(loginhistory.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
