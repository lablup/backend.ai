// Package runtimevariantapi holds the operations of the runtime variant and the runtime
// variant preset the REST handler and the GraphQL resolver call.
package runtimevariantapi

import (
	"context"
	"math"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// VariantOps are the operations of the runtime variant the API calls. The store methods
// document the permission and the failures of each.
type VariantOps interface {
	capability.Creator[runtimevariant.VariantCreateInput, runtimevariant.Variant]
	capability.Getter[entity.RuntimeVariantID, runtimevariant.Variant]
	capability.Updater[entity.RuntimeVariantID, runtimevariant.VariantUpdateInput, runtimevariant.VariantUpdateItem, runtimevariant.Variant]
	capability.Purger[entity.RuntimeVariantID, runtimevariant.Variant]
	capability.GlobalOffsetSearcher[runtimevariant.VariantSearchInput, runtimevariant.Variant]
	// PublicSearch searches the runtime variants for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in runtimevariant.VariantSearchInput) (query.Result[runtimevariant.Variant], error)
}

// PresetOps are the operations of the runtime variant preset the API calls.
type PresetOps interface {
	capability.Creator[runtimevariant.PresetCreateInput, runtimevariant.Preset]
	capability.Getter[entity.RuntimeVariantPresetID, runtimevariant.Preset]
	capability.Updater[entity.RuntimeVariantPresetID, runtimevariant.PresetUpdateInput, runtimevariant.PresetUpdateItem, runtimevariant.Preset]
	capability.Purger[entity.RuntimeVariantPresetID, runtimevariant.Preset]
	capability.GlobalOffsetSearcher[runtimevariant.PresetSearchInput, runtimevariant.Preset]
	// PublicSearch searches the runtime variant presets for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in runtimevariant.PresetSearchInput) (query.Result[runtimevariant.Preset], error)
	// ListByVariant reads one page of the presets under each runtime variant.
	ListByVariant(ctx context.Context, in runtimevariant.VariantListInput) (runtimevariant.VariantLists, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(runtimevariant.VariantType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(runtimevariant.PresetType(), op, errcode.InvalidInput).WithMsg(msg)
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

// MetricsEndpoint converts the port and path of a request. A port that is no port number is
// kept as none, which the domain rules refuse.
func MetricsEndpoint(port int, path string) metricsendpoint.Endpoint {
	const maxPortNumber = math.MaxUint16
	if port < 0 || port > maxPortNumber {
		port = 0
	}
	return metricsendpoint.Endpoint{Port: int32(port), Path: path}
}
