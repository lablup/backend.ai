// Package devicemodelapi holds the operations of the device model the REST handler and the
// GraphQL resolvers call, and the error of a filter they cannot state in the schema.
package devicemodelapi

import (
	"context"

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
	capability.GlobalOffsetSearcher[devicemodel.SearchInput, devicemodel.DeviceModel]
	// PublicSearch searches the device models for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(devicemodel.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
