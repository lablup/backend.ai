// Package loginsessionapi holds the operations of the login sessions the REST handler and the
// GraphQL resolver call.
package loginsessionapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the login sessions the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	// GlobalSearch reads one page of the sessions of every user.
	GlobalSearch(ctx context.Context, in loginsession.SearchInput) (query.Result[loginsession.LoginSession], error)
	// ScopedSearch reads one page of the sessions of the users of in.
	ScopedSearch(ctx context.Context, in loginsession.ScopedSearchInput) (query.Result[loginsession.LoginSession], error)
	// MySearch reads one page of the sessions of the acting user.
	MySearch(ctx context.Context, in loginsession.SearchInput) (query.Result[loginsession.LoginSession], error)
	// Revoke ends a session.
	Revoke(ctx context.Context, id entity.LoginSessionID) (loginsession.LoginSession, error)
	// PartialBulkRevoke ends each session of ids.
	PartialBulkRevoke(ctx context.Context, ids []entity.LoginSessionID) (query.Partial[entity.LoginSessionID, loginsession.LoginSession], error)
	// RevokeUser ends every active session of a user and returns them.
	RevokeUser(ctx context.Context, user entity.UserID) ([]loginsession.LoginSession, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(loginsession.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
