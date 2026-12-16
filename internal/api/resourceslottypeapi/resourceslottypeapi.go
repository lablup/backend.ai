// Package resourceslottypeapi holds the operations of the resource slot type the REST handler
// and the GraphQL resolvers call, and the errors of a request that breaks a rule the schema
// cannot state.
package resourceslottypeapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

// Ops are the operations of the resource slot type the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[resourceslottype.CreateInput, resourceslottype.ResourceSlotType]
	capability.Getter[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]
	capability.Updater[entity.ResourceSlotTypeID, resourceslottype.UpdateInput, resourceslottype.UpdateItem, resourceslottype.ResourceSlotType]
	capability.Purger[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]
	capability.GlobalOffsetSearcher[resourceslottype.SearchInput, resourceslottype.ResourceSlotType]
	capability.GlobalAggregator[resourceslottype.AggregateInput]
	// PublicSearch searches the resource slot types for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in resourceslottype.SearchInput) (query.Result[resourceslottype.ResourceSlotType], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(resourceslottype.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(resourceslottype.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedIncludeEmpty is the message of a group with includeEmpty, which is not supported.
const UnsupportedIncludeEmpty = "includeEmpty is not supported"

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
