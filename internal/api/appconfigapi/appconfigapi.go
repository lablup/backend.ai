package appconfigapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// DefinitionOps are the operations of the definition the API calls. The store methods
// document the permission and the failures of each.
type DefinitionOps interface {
	capability.Creator[appconfig.DefinitionCreateInput, appconfig.Definition]
	capability.Getter[entity.AppConfigDefinitionID, appconfig.Definition]
	capability.GlobalOffsetSearcher[appconfig.DefinitionSearchInput, appconfig.Definition]
	Purge(ctx context.Context, id entity.AppConfigDefinitionID) (appconfig.Definition, error)
	PartialBulkPurge(ctx context.Context, ids []entity.AppConfigDefinitionID) (query.Partial[entity.AppConfigDefinitionID, appconfig.Definition], error)
}

// Stores are the stores the API of the app config calls.
type Stores struct {
	Definitions DefinitionOps
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator:
// query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(t entity.Type, msg string) error {
	return errcode.NewEntity(t, errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
