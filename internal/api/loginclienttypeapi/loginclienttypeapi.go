// Package loginclienttypeapi holds the operations of the login client type the REST handler
// and the GraphQL resolver call.
package loginclienttypeapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the login client type the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[loginclienttype.CreateInput, loginclienttype.LoginClientType]
	capability.Getter[entity.LoginClientTypeID, loginclienttype.LoginClientType]
	capability.Updater[entity.LoginClientTypeID, loginclienttype.UpdateInput, loginclienttype.UpdateItem, loginclienttype.LoginClientType]
	capability.Purger[entity.LoginClientTypeID, loginclienttype.LoginClientType]
	capability.GlobalOffsetSearcher[loginclienttype.SearchInput, loginclienttype.LoginClientType]
	// PublicSearch searches the login client types for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in loginclienttype.SearchInput) (query.Result[loginclienttype.LoginClientType], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(loginclienttype.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
