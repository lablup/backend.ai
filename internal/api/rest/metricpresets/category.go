package metricpresetsrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/metricpresetcategoryapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/metricpresets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminCreateMetricPresetCategory creates a metric preset category.
func (h *Handler) AdminCreateMetricPresetCategory(ctx context.Context, req gen.AdminCreateMetricPresetCategoryRequestObject) (gen.AdminCreateMetricPresetCategoryResponseObject, error) {
	v, err := h.categories.Create(ctx, metricpresetcategory.CreateInput{Name: req.Body.Name, Description: req.Body.Description})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateMetricPresetCategory201JSONResponse(categoryResponse(v)), nil
}

// GetMetricPresetCategory reads one metric preset category.
func (h *Handler) GetMetricPresetCategory(ctx context.Context, req gen.GetMetricPresetCategoryRequestObject) (gen.GetMetricPresetCategoryResponseObject, error) {
	v, err := h.categories.Get(ctx, categoryID(req.MetricPresetCategoryId))
	if err != nil {
		return nil, err
	}
	return gen.GetMetricPresetCategory200JSONResponse(categoryResponse(v)), nil
}

// PublicSearchMetricPresetCategories reads one page of metric preset categories for any account.
func (h *Handler) PublicSearchMetricPresetCategories(ctx context.Context, req gen.PublicSearchMetricPresetCategoriesRequestObject) (gen.PublicSearchMetricPresetCategoriesResponseObject, error) {
	var in metricpresetcategory.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = categoryBaseFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = categoryOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.categories.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchMetricPresetCategories200JSONResponse(categoryPage(res)), nil
}

// AdminSearchMetricPresetCategories reads one page of metric preset categories.
func (h *Handler) AdminSearchMetricPresetCategories(ctx context.Context, req gen.AdminSearchMetricPresetCategoriesRequestObject) (gen.AdminSearchMetricPresetCategoriesResponseObject, error) {
	var in metricpresetcategory.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = categoryAdminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = categoryOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.categories.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchMetricPresetCategories200JSONResponse(categoryPage(res)), nil
}

// UpdateMetricPresetCategory changes the fields sent.
func (h *Handler) UpdateMetricPresetCategory(ctx context.Context, req gen.UpdateMetricPresetCategoryRequestObject) (gen.UpdateMetricPresetCategoryResponseObject, error) {
	var in metricpresetcategory.UpdateInput
	if req.Body.Name != nil {
		in.Name = patch.Set(*req.Body.Name)
	}
	in.Description = req.Body.Description
	v, err := h.categories.Update(ctx, categoryID(req.MetricPresetCategoryId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateMetricPresetCategory200JSONResponse(categoryResponse(v)), nil
}

// PurgeMetricPresetCategory deletes a metric preset category.
func (h *Handler) PurgeMetricPresetCategory(ctx context.Context, req gen.PurgeMetricPresetCategoryRequestObject) (gen.PurgeMetricPresetCategoryResponseObject, error) {
	v, err := h.categories.Purge(ctx, categoryID(req.MetricPresetCategoryId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeMetricPresetCategory200JSONResponse(categoryResponse(v)), nil
}

// PartialBulkPurgeMetricPresetCategory deletes each category of the ids.
func (h *Handler) PartialBulkPurgeMetricPresetCategory(ctx context.Context, req gen.PartialBulkPurgeMetricPresetCategoryRequestObject) (gen.PartialBulkPurgeMetricPresetCategoryResponseObject, error) {
	ids := make([]entity.MetricPresetCategoryID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = categoryID(id)
	}
	res, err := h.categories.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkMetricPresetCategoryPayload{
		Successes: make([]gen.MetricPresetCategory, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, categoryResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: metricpresetcategoryapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeMetricPresetCategory200JSONResponse(out), nil
}

func categoryID(id openapi_types.UUID) entity.MetricPresetCategoryID {
	return entity.NewID[entity.MetricPresetCategoryKind](id)
}

func categoryResponse(v metricpresetcategory.MetricPresetCategory) gen.MetricPresetCategory {
	return gen.MetricPresetCategory{Id: v.ID.UUID(), Name: v.Name, Description: v.Description, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

func categoryPage(res query.Result[metricpresetcategory.MetricPresetCategory]) gen.MetricPresetCategoryPage {
	out := gen.MetricPresetCategoryPage{Items: make([]gen.MetricPresetCategory, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, categoryResponse(v))
	}
	return out
}

func categoryOrders(keys []gen.MetricPresetCategoryOrderBy) ([]query.Order[metricpresetcategory.OrderField], error) {
	out := make([]query.Order[metricpresetcategory.OrderField], 0, len(keys))
	for _, k := range keys {
		var field metricpresetcategory.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = metricpresetcategory.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = metricpresetcategory.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(metricpresetcategoryapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[metricpresetcategory.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func categoryAdminFilter(f gen.AdminMetricPresetCategoryFilter) (metricpresetcategory.Filter, error) {
	out, err := categoryBaseFilter(gen.MetricPresetCategoryFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name, UpdatedAt: f.UpdatedAt})
	if err != nil {
		return out, err
	}
	if f.Presets != nil {
		out.Presets = presetRelation(f.Presets)
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = categoryNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = categoryNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = categoryNested(f.NOT)
	return out, err
}

func categoryNested(list *[]gen.AdminMetricPresetCategoryFilter) ([]metricpresetcategory.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]metricpresetcategory.Filter, len(*list))
	for i, f := range *list {
		c, err := categoryAdminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func categoryBaseFilter(f gen.MetricPresetCategoryFilter) (metricpresetcategory.Filter, error) {
	var out metricpresetcategory.Filter
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.EntityID = restfilter.UUID((*restfilter.UUIDInput)(f.Id))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

// presetRelation converts the filter on the metric presets of a category.
func presetRelation(f *gen.MetricPresetRelationFilter) *query.Relation[metricpresetcategory.PresetFilter] {
	one := func(p *gen.MetricPresetFilter) *metricpresetcategory.PresetFilter {
		if p == nil {
			return nil
		}
		return &metricpresetcategory.PresetFilter{
			EntityID: restfilter.UUID((*restfilter.UUIDInput)(p.Id)), Name: restfilter.String((*restfilter.StringInput)(p.Name)),
			MetricName: restfilter.String((*restfilter.StringInput)(p.MetricName)),
			CategoryID: restfilter.UUID((*restfilter.UUIDInput)(p.CategoryId)),
			CreatedAt:  restfilter.DateTime((*restfilter.DateTimeInput)(p.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.UpdatedAt)),
		}
	}
	return &query.Relation[metricpresetcategory.PresetFilter]{Some: one(f.Some), Every: one(f.Every), None: one(f.None), Exists: f.Exists}
}
