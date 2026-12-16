package sessionprofileapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
)

// Ops are the operations of the session profile the API calls. The store methods document the
// permission and the failures of each. A session profile has no partial bulk update or purge.
type Ops interface {
	capability.Creator[sessionprofile.CreateInput, sessionprofile.Profile]
	capability.Getter[entity.SessionProfileID, sessionprofile.Profile]
	capability.GlobalOffsetSearcher[sessionprofile.SearchInput, sessionprofile.Profile]
	capability.GlobalAggregator[sessionprofile.AggregateInput]
	Update(ctx context.Context, id entity.SessionProfileID, in sessionprofile.UpdateInput) (sessionprofile.Profile, error)
	Purge(ctx context.Context, id entity.SessionProfileID) (sessionprofile.Profile, error)
	// ScopedSearch searches the profiles of the users, projects and domains of the scope.
	ScopedSearch(ctx context.Context, in sessionprofile.ScopedSearchInput) (query.Result[sessionprofile.Profile], error)
}

// Stores are the stores the API of the session profile calls.
type Stores struct {
	SessionProfiles Ops
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(sessionprofile.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(sessionprofile.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
