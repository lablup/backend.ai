package metricpresetsrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/metricpresets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminCreateMetricPreset creates a metric preset.
func (h *Handler) AdminCreateMetricPreset(ctx context.Context, req gen.AdminCreateMetricPresetRequestObject) (gen.AdminCreateMetricPresetResponseObject, error) {
	b := req.Body
	in := metricpreset.CreateInput{
		Name: b.Name, Description: b.Description, MetricName: b.MetricName, QueryTemplate: b.QueryTemplate,
		TimeWindow: b.TimeWindow, FilterLabels: b.FilterLabels, GroupLabels: b.GroupLabels,
	}
	if b.Rank != nil {
		in.Rank = b.Rank
	}
	if b.CategoryId != nil {
		id := categoryID(*b.CategoryId)
		in.CategoryID = &id
	}
	if b.TargetType != nil {
		t := metricpreset.TargetType(*b.TargetType)
		in.TargetType = &t
	}
	v, err := h.presets.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateMetricPreset201JSONResponse(presetResponse(v)), nil
}

// GetMetricPreset reads one metric preset.
func (h *Handler) GetMetricPreset(ctx context.Context, req gen.GetMetricPresetRequestObject) (gen.GetMetricPresetResponseObject, error) {
	v, err := h.presets.Get(ctx, presetID(req.MetricPresetId))
	if err != nil {
		return nil, err
	}
	return gen.GetMetricPreset200JSONResponse(presetResponse(v)), nil
}

// PublicSearchMetricPresets reads one page of metric presets for any account.
func (h *Handler) PublicSearchMetricPresets(ctx context.Context, req gen.PublicSearchMetricPresetsRequestObject) (gen.PublicSearchMetricPresetsResponseObject, error) {
	var in metricpreset.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = presetBaseFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = presetOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.presets.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchMetricPresets200JSONResponse(presetPage(res)), nil
}

// AdminSearchMetricPresets reads one page of metric presets.
func (h *Handler) AdminSearchMetricPresets(ctx context.Context, req gen.AdminSearchMetricPresetsRequestObject) (gen.AdminSearchMetricPresetsResponseObject, error) {
	var in metricpreset.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = presetAdminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = presetOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.presets.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchMetricPresets200JSONResponse(presetPage(res)), nil
}

// UpdateMetricPreset changes the fields sent.
func (h *Handler) UpdateMetricPreset(ctx context.Context, req gen.UpdateMetricPresetRequestObject) (gen.UpdateMetricPresetResponseObject, error) {
	in, err := presetUpdateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.presets.Update(ctx, presetID(req.MetricPresetId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateMetricPreset200JSONResponse(presetResponse(v)), nil
}

// PurgeMetricPreset deletes a metric preset.
func (h *Handler) PurgeMetricPreset(ctx context.Context, req gen.PurgeMetricPresetRequestObject) (gen.PurgeMetricPresetResponseObject, error) {
	v, err := h.presets.Purge(ctx, presetID(req.MetricPresetId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeMetricPreset200JSONResponse(presetResponse(v)), nil
}

// PartialBulkUpdateMetricPreset updates each metric preset of the items.
func (h *Handler) PartialBulkUpdateMetricPreset(ctx context.Context, req gen.PartialBulkUpdateMetricPresetRequestObject) (gen.PartialBulkUpdateMetricPresetResponseObject, error) {
	items := make([]metricpreset.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := presetUpdateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = metricpreset.UpdateItem{ID: presetID(it.Id), Input: in}
	}
	res, err := h.presets.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateMetricPreset200JSONResponse(presetPayload(res)), nil
}

// PartialBulkPurgeMetricPreset deletes each metric preset of the ids.
func (h *Handler) PartialBulkPurgeMetricPreset(ctx context.Context, req gen.PartialBulkPurgeMetricPresetRequestObject) (gen.PartialBulkPurgeMetricPresetResponseObject, error) {
	ids := make([]entity.MetricPresetID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = presetID(id)
	}
	res, err := h.presets.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeMetricPreset200JSONResponse(presetPayload(res)), nil
}

func presetID(id openapi_types.UUID) entity.MetricPresetID {
	return entity.NewID[entity.MetricPresetKind](id)
}

// presetUpdateInput converts an update body: a field left out stays, and a description, a
// category and a time window sent as null are cleared.
func presetUpdateInput(b gen.UpdateMetricPresetInput) (metricpreset.UpdateInput, error) {
	var in metricpreset.UpdateInput
	set := func(dst *patch.Value[string], v *string) {
		if v != nil {
			*dst = patch.Set(*v)
		}
	}
	set(&in.Name, b.Name)
	set(&in.MetricName, b.MetricName)
	set(&in.QueryTemplate, b.QueryTemplate)
	in.Description, in.TimeWindow = b.Description, b.TimeWindow
	if b.Rank != nil {
		in.Rank = patch.Set(*b.Rank)
	}
	if b.TargetType != nil {
		in.TargetType = patch.Set(metricpreset.TargetType(*b.TargetType))
	}
	if b.FilterLabels != nil {
		in.FilterLabels = patch.Set(*b.FilterLabels)
	}
	if b.GroupLabels != nil {
		in.GroupLabels = patch.Set(*b.GroupLabels)
	}
	switch {
	case b.CategoryId.IsNull():
		in.CategoryID = patch.Null[entity.MetricPresetCategoryID]()
	case b.CategoryId.IsSet():
		raw, _ := b.CategoryId.Get()
		id, err := entity.ParseID[entity.MetricPresetCategoryKind](raw)
		if err != nil {
			return in, metricpresetapi.InvalidInput(errcode.Update, "category_id is not a UUID")
		}
		in.CategoryID = patch.Set(id)
	}
	return in, nil
}

func presetResponse(v metricpreset.MetricPreset) gen.MetricPreset {
	out := gen.MetricPreset{
		Id: v.ID.UUID(), Name: v.Name, Description: v.Description, Rank: int(v.Rank), MetricName: v.MetricName,
		QueryTemplate: v.QueryTemplate, TimeWindow: v.TimeWindow, FilterLabels: v.FilterLabels, GroupLabels: v.GroupLabels,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.CategoryID != nil {
		id := v.CategoryID.UUID()
		out.CategoryId = &id
	}
	if v.TargetType != nil {
		t := gen.MetricPresetTargetType(*v.TargetType)
		out.TargetType = &t
	}
	return out
}

func presetPage(res query.Result[metricpreset.MetricPreset]) gen.MetricPresetPage {
	out := gen.MetricPresetPage{Items: make([]gen.MetricPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, presetResponse(v))
	}
	return out
}

func presetPayload(res query.Partial[entity.MetricPresetID, metricpreset.MetricPreset]) gen.PartialBulkMetricPresetPayload {
	out := gen.PartialBulkMetricPresetPayload{
		Successes: make([]gen.MetricPreset, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, presetResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: metricpresetapi.FailureMessage(f.Err)})
	}
	return out
}

func presetOrders(keys []gen.MetricPresetOrderBy) ([]query.Order[metricpreset.OrderField], error) {
	out := make([]query.Order[metricpreset.OrderField], 0, len(keys))
	for _, k := range keys {
		var field metricpreset.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = metricpreset.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = metricpreset.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = metricpreset.OrderName, *k.Name
		case k.Rank != nil:
			field, dir = metricpreset.OrderRank, *k.Rank
		default:
			continue
		}
		d, err := restfilter.Direction(metricpresetapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[metricpreset.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func presetAdminFilter(f gen.AdminMetricPresetFilter) (metricpreset.Filter, error) {
	out, err := presetBaseFilter(gen.MetricPresetFilter{
		CategoryId: f.CategoryId, CreatedAt: f.CreatedAt, Id: f.Id, MetricName: f.MetricName, Name: f.Name, UpdatedAt: f.UpdatedAt,
	})
	if err != nil {
		return out, err
	}
	if f.Category != nil {
		out.Category = categoryRelation(f.Category)
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = presetNested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = presetNested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = presetNested(f.NOT)
	return out, err
}

func presetNested(list *[]gen.AdminMetricPresetFilter) ([]metricpreset.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]metricpreset.Filter, len(*list))
	for i, f := range *list {
		c, err := presetAdminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func presetBaseFilter(f gen.MetricPresetFilter) (metricpreset.Filter, error) {
	var out metricpreset.Filter
	out.Name = restfilter.String((*restfilter.StringInput)(f.Name))
	out.MetricName = restfilter.String((*restfilter.StringInput)(f.MetricName))
	out.EntityID, out.CategoryID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.CategoryId))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	return out, nil
}

// categoryRelation converts the filter on the category of a metric preset.
func categoryRelation(f *gen.MetricPresetCategoryRelationFilter) *query.Relation[metricpreset.CategoryFilter] {
	one := func(c *gen.MetricPresetCategoryFilter) *metricpreset.CategoryFilter {
		if c == nil {
			return nil
		}
		return &metricpreset.CategoryFilter{
			EntityID: restfilter.UUID((*restfilter.UUIDInput)(c.Id)), Name: restfilter.String((*restfilter.StringInput)(c.Name)),
			CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(c.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(c.UpdatedAt)),
		}
	}
	return &query.Relation[metricpreset.CategoryFilter]{Some: one(f.Some), Every: one(f.Every), None: one(f.None), Exists: f.Exists}
}
