// Package usertokenapi holds the operations of the user tokens the REST handler calls.
package usertokenapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

// Ops are the operations of the user tokens the API calls. The store methods document the
// permission and the failures of each. There is no issue: the server issues a token with its
// admin command.
type Ops interface {
	// GlobalSearch reads one page of the tokens of every user.
	GlobalSearch(ctx context.Context, in usertoken.SearchInput) (query.Result[usertoken.Token], error)
	// MySearch reads one page of the tokens of the acting user.
	MySearch(ctx context.Context, in usertoken.SearchInput) (query.Result[usertoken.Token], error)
	// Revoke ends a token.
	Revoke(ctx context.Context, id entity.UserTokenID) (usertoken.Token, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(usertoken.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
