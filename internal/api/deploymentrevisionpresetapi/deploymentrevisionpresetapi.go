// Package deploymentrevisionpresetapi holds the operations of the deployment revision preset
// the REST handler and the GraphQL resolver call.
package deploymentrevisionpresetapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the deployment revision preset the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	capability.Creator[deploymentrevisionpreset.CreateInput, deploymentrevisionpreset.Preset]
	capability.Getter[entity.DeploymentPresetID, deploymentrevisionpreset.Preset]
	capability.Updater[entity.DeploymentPresetID, deploymentrevisionpreset.UpdateInput, deploymentrevisionpreset.UpdateItem, deploymentrevisionpreset.Preset]
	capability.Purger[entity.DeploymentPresetID, deploymentrevisionpreset.Preset]
	capability.GlobalOffsetSearcher[deploymentrevisionpreset.SearchInput, deploymentrevisionpreset.Preset]
	// PublicSearch searches the presets for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(deploymentrevisionpreset.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
