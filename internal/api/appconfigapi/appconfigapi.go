package appconfigapi

import (
	"context"
	"net/http"
	"strings"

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

// AllowListItemOps are the operations of the allow list item the API calls.
type AllowListItemOps interface {
	capability.Creator[appconfig.AllowListItemCreateInput, appconfig.AllowListItem]
	capability.Getter[entity.AppConfigAllowListItemID, appconfig.AllowListItem]
	capability.Updater[entity.AppConfigAllowListItemID, appconfig.AllowListItemUpdateInput, appconfig.AllowListItemUpdateItem, appconfig.AllowListItem]
	capability.GlobalOffsetSearcher[appconfig.AllowListItemSearchInput, appconfig.AllowListItem]
	Purge(ctx context.Context, id entity.AppConfigAllowListItemID) (appconfig.AllowListItem, error)
	PartialBulkPurge(ctx context.Context, ids []entity.AppConfigAllowListItemID) (query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem], error)
}

// Stores are the stores the API of the app config calls.
type Stores struct {
	Definitions DefinitionOps
	AllowList   AllowListItemOps
}

// UnsupportedRankOperators is the message of a rank filter that sets a range operator: the
// search compares the rank for equality only.
const UnsupportedRankOperators = "the range operators of a rank filter are not supported"

// ScopeTypeFromAPI converts the upper case scope type of the API.
func ScopeTypeFromAPI(s string) appconfig.ScopeType { return appconfig.ScopeType(strings.ToLower(s)) }

// ScopeTypeToAPI converts a scope type to the upper case value of the API.
func ScopeTypeToAPI(t appconfig.ScopeType) string { return strings.ToUpper(string(t)) }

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
