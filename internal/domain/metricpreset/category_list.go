package metricpreset

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CategoryListInput is the input of the list of the metric presets under several categories.
// Each category has its own page: Filter, Order, Page and Skip apply to each of them. A nil
// Order is rank ascending.
type CategoryListInput struct {
	Categories []entity.MetricPresetCategoryID
	Filter     Filter
	Order      []query.Order[OrderField]
	Page       query.Page
	Skip       query.Skip
}

// CategoryList is the page of the metric presets under one category.
type CategoryList struct {
	CategoryID entity.MetricPresetCategoryID
	Page       query.Result[MetricPreset]
}

// ListByCategoryOperation is the list of the metric presets under several categories.
func ListByCategoryOperation() rbac.Operation {
	return operation(rbac.PermissionRead, "list_metric_presets_of_categories", errcode.Search)
}
