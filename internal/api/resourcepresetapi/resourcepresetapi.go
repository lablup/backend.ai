// Package resourcepresetapi holds the operations of the resource preset the REST handler and
// the GraphQL resolver call.
package resourcepresetapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
)

// Ops are the operations of the resource preset the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[resourcepreset.CreateInput, resourcepreset.ResourcePreset]
	capability.Getter[entity.ResourcePresetID, resourcepreset.ResourcePreset]
	capability.Updater[entity.ResourcePresetID, resourcepreset.UpdateInput, resourcepreset.UpdateItem, resourcepreset.ResourcePreset]
	capability.Purger[entity.ResourcePresetID, resourcepreset.ResourcePreset]
	capability.GlobalOffsetSearcher[resourcepreset.SearchInput, resourcepreset.ResourcePreset]
	capability.ScopedOffsetSearcher[entity.ResourceGroupID, resourcepreset.SearchInput, resourcepreset.ResourcePreset]
	capability.GlobalAggregator[resourcepreset.AggregateInput]
	// Move changes the resource group of a preset, or makes it a preset of no group.
	Move(ctx context.Context, in resourcepreset.MoveInput) (resourcepreset.ResourcePreset, error)
	// PublicSearch searches the presets of no resource group, which every user may read.
	PublicSearch(ctx context.Context, in resourcepreset.SearchInput) (query.Result[resourcepreset.ResourcePreset], error)
	// ListUnderGroups reads one page of the presets under each resource group.
	ListUnderGroups(ctx context.Context, in resourcepreset.GroupListInput) ([]resourcepreset.GroupList, error)
}

// Stores are the stores the API of the resource preset calls.
type Stores struct {
	ResourcePresets Ops
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(resourcepreset.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(resourcepreset.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
