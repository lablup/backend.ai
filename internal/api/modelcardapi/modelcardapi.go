// Package modelcardapi holds the operations of the model card the REST handler and the GraphQL
// resolver call.
package modelcardapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the model card the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[modelcard.CreateInput, modelcard.ModelCard]
	capability.Getter[entity.ModelCardID, modelcard.ModelCard]
	capability.Updater[entity.ModelCardID, modelcard.UpdateInput, modelcard.UpdateItem, modelcard.ModelCard]
	capability.Purger[entity.ModelCardID, modelcard.ModelCard]
	capability.GlobalOffsetSearcher[modelcard.SearchInput, modelcard.ModelCard]
	capability.ScopedOffsetSearcher[modelcard.Scope, modelcard.SearchInput, modelcard.ModelCard]
	capability.ParentLister[modelcard.Scope, modelcard.SearchInput, modelcard.ModelCard]
	// AvailablePresets searches the deployment revision presets whose resources meet the
	// requirements of a model card.
	AvailablePresets(ctx context.Context, id entity.ModelCardID, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(modelcard.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
