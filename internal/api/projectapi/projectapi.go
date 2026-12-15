package projectapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
)

// Ops are the operations of the project the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[project.CreateInput, project.Project]
	capability.Getter[entity.ProjectID, project.Project]
	capability.Updater[entity.ProjectID, project.UpdateInput, project.UpdateItem, project.Project]
	capability.SoftDeleter[entity.ProjectID, project.Project]
	capability.Purger[entity.ProjectID, project.Project]
	capability.GlobalOffsetSearcher[project.SearchInput, project.Project]
	// Join puts the users on the project and returns the users that joined; Leave takes them
	// off and returns the users that were on it.
	Join(ctx context.Context, in project.MembershipInput) ([]entity.UserID, error)
	Leave(ctx context.Context, in project.MembershipInput) ([]entity.UserID, error)
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(project.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(project.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
