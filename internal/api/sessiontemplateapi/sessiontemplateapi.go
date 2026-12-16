package sessiontemplateapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// Ops are the operations of the session template the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[sessiontemplate.CreateInput, sessiontemplate.SessionTemplate]
	capability.Getter[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	capability.Updater[entity.SessionTemplateID, sessiontemplate.UpdateInput, sessiontemplate.UpdateItem, sessiontemplate.SessionTemplate]
	capability.SoftDeleter[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	capability.Purger[entity.SessionTemplateID, sessiontemplate.SessionTemplate]
	capability.GlobalOffsetSearcher[sessiontemplate.SearchInput, sessiontemplate.SessionTemplate]
	capability.ScopedOffsetSearcher[sessiontemplate.Scope, sessiontemplate.SearchInput, sessiontemplate.SessionTemplate]
	// MySearch searches the templates of the acting user.
	MySearch(ctx context.Context, in sessiontemplate.SearchInput) (query.Result[sessiontemplate.SessionTemplate], error)
}

// Stores are the stores the API of the session template calls.
type Stores struct {
	SessionTemplates Ops
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(sessiontemplate.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(sessiontemplate.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
