// Package metricpresetcategoryapi holds the operations of the metric preset category the REST handler
// and the GraphQL resolver call.
package metricpresetcategoryapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the metric preset category the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[metricpresetcategory.CreateInput, metricpresetcategory.MetricPresetCategory]
	capability.Getter[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory]
	// Update changes the fields sent; the category has no bulk update.
	Update(ctx context.Context, id entity.MetricPresetCategoryID, in metricpresetcategory.UpdateInput) (metricpresetcategory.MetricPresetCategory, error)
	capability.Purger[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory]
	capability.GlobalOffsetSearcher[metricpresetcategory.SearchInput, metricpresetcategory.MetricPresetCategory]
	// PublicSearch searches the metric preset categorys for an account that may read in the public scope.
	PublicSearch(ctx context.Context, in metricpresetcategory.SearchInput) (query.Result[metricpresetcategory.MetricPresetCategory], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(metricpresetcategory.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
