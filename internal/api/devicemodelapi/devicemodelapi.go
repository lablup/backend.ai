// Package devicemodelapi holds the operations of the device model the REST handler and the
// GraphQL resolvers call, and the error of a filter they cannot state in the schema.
package devicemodelapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the device model the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]
	capability.Updater[devicemodelentity.DeviceModelID, devicemodel.UpdateInput, devicemodel.UpdateItem, devicemodel.DeviceModel]
	capability.Purger[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]
	// Merge merges one device model into another of the same memory.
	Merge(ctx context.Context, in devicemodel.MergeInput) (devicemodel.DeviceModel, error)
	capability.GlobalOffsetSearcher[devicemodel.SearchInput, devicemodel.DeviceModel]
	// PublicSearch searches the device models for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(devicemodel.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
