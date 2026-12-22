// Package metricpresetapi holds the operations of the metric preset the REST handler
// and the GraphQL resolver call.
package metricpresetapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the metric preset the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[metricpreset.CreateInput, metricpreset.MetricPreset]
	capability.Getter[entity.MetricPresetID, metricpreset.MetricPreset]
	capability.Updater[entity.MetricPresetID, metricpreset.UpdateInput, metricpreset.UpdateItem, metricpreset.MetricPreset]
	capability.Purger[entity.MetricPresetID, metricpreset.MetricPreset]
	capability.GlobalOffsetSearcher[metricpreset.SearchInput, metricpreset.MetricPreset]
	// PublicSearch searches the metric presets for an account that may read in the public scope.
	// ListByCategory reads one page of the presets under each category.
	ListByCategory(ctx context.Context, in metricpreset.CategoryListInput) (metricpreset.CategoryLists, error)
	PublicSearch(ctx context.Context, in metricpreset.SearchInput) (query.Result[metricpreset.MetricPreset], error)
}

// Runner runs the metric presets: the three runs of the API. The service of the metric preset
// implements it; each method documents its permission there.
type Runner interface {
	// ScopedExecute runs the preset for one scope the acting user may read.
	ScopedExecute(ctx context.Context, id entity.MetricPresetID, scope metricpreset.Scope, in metricpreset.ExecuteInput) (metric.Result, error)
	// AdminExecute runs the preset over the whole system.
	AdminExecute(ctx context.Context, id entity.MetricPresetID, in metricpreset.ExecuteInput) (metric.Result, error)
	// AdminPreview runs a template that is not stored over the whole system.
	AdminPreview(ctx context.Context, in metricpreset.PreviewInput) (metric.Result, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(metricpreset.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(metricpreset.Type(), op, errcode.InvalidInput).WithMsg(msg)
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
