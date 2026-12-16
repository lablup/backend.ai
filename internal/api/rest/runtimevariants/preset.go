package runtimevariantsrest

import (
	"context"
	"encoding/json"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/runtimevariants/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/runtimevariantapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// AdminCreateRuntimeVariantPreset creates a runtime variant preset.
func (h *Handler) AdminCreateRuntimeVariantPreset(ctx context.Context, req gen.AdminCreateRuntimeVariantPresetRequestObject) (gen.AdminCreateRuntimeVariantPresetResponseObject, error) {
	b := req.Body
	in := runtimevariant.PresetCreateInput{
		RuntimeVariantID: variantID(b.RuntimeVariantId), Name: b.Name, Description: b.Description, Category: b.Category,
		DisplayName: b.DisplayName, Target: runtimevariant.PresetTarget(b.PresetTarget),
		ValueType: runtimevariant.PresetValueType(b.ValueType), DefaultValue: b.DefaultValue, Key: b.Key,
		AddedVersion: b.AddedVersion, DeprecatedVersion: b.DeprecatedVersion,
	}
	if b.Required != nil {
		in.Required = *b.Required
	}
	if b.UiOption != nil {
		raw, err := json.Marshal(*b.UiOption)
		if err != nil {
			return nil, runtimevariantapi.InvalidInput(errcode.Create, "ui_option is not JSON")
		}
		in.UIOption = raw
	}
	v, err := h.presets.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateRuntimeVariantPreset201JSONResponse(presetResponse(v)), nil
}

// GetRuntimeVariantPreset reads one runtime variant preset.
func (h *Handler) GetRuntimeVariantPreset(ctx context.Context, req gen.GetRuntimeVariantPresetRequestObject) (gen.GetRuntimeVariantPresetResponseObject, error) {
	v, err := h.presets.Get(ctx, presetID(req.RuntimeVariantPresetId))
	if err != nil {
		return nil, err
	}
	return gen.GetRuntimeVariantPreset200JSONResponse(presetResponse(v)), nil
}

// PublicSearchRuntimeVariantPresets reads one page of runtime variant presets for any account.
func (h *Handler) PublicSearchRuntimeVariantPresets(ctx context.Context, req gen.PublicSearchRuntimeVariantPresetsRequestObject) (gen.PublicSearchRuntimeVariantPresetsResponseObject, error) {
	var in runtimevariant.PresetSearchInput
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
	return gen.PublicSearchRuntimeVariantPresets200JSONResponse(presetPage(res)), nil
}

// AdminSearchRuntimeVariantPresets reads one page of runtime variant presets.
func (h *Handler) AdminSearchRuntimeVariantPresets(ctx context.Context, req gen.AdminSearchRuntimeVariantPresetsRequestObject) (gen.AdminSearchRuntimeVariantPresetsResponseObject, error) {
	var in runtimevariant.PresetSearchInput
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
	return gen.AdminSearchRuntimeVariantPresets200JSONResponse(presetPage(res)), nil
}

// SearchRuntimeVariantPresetsOfVariant reads one page of the presets of one runtime variant.
// A runtime variant that does not exist or that the acting user may not read is the error of
// the request.
func (h *Handler) SearchRuntimeVariantPresetsOfVariant(ctx context.Context, req gen.SearchRuntimeVariantPresetsOfVariantRequestObject) (gen.SearchRuntimeVariantPresetsOfVariantResponseObject, error) {
	parent := variantID(req.RuntimeVariantId)
	in := runtimevariant.VariantListInput{Variants: []entity.RuntimeVariantID{parent}}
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
	res, err := h.presets.ListByVariant(ctx, in)
	if err != nil {
		return nil, err
	}
	for _, f := range res.Failed {
		return nil, f.Err
	}
	for _, l := range res.Successes {
		if l.VariantID == parent {
			return gen.SearchRuntimeVariantPresetsOfVariant200JSONResponse(presetPage(l.Page)), nil
		}
	}
	return gen.SearchRuntimeVariantPresetsOfVariant200JSONResponse(gen.RuntimeVariantPresetPage{Items: []gen.RuntimeVariantPreset{}}), nil
}

// UpdateRuntimeVariantPreset changes the fields sent.
func (h *Handler) UpdateRuntimeVariantPreset(ctx context.Context, req gen.UpdateRuntimeVariantPresetRequestObject) (gen.UpdateRuntimeVariantPresetResponseObject, error) {
	in, err := presetUpdateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.presets.Update(ctx, presetID(req.RuntimeVariantPresetId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateRuntimeVariantPreset200JSONResponse(presetResponse(v)), nil
}

// PurgeRuntimeVariantPreset deletes a runtime variant preset.
func (h *Handler) PurgeRuntimeVariantPreset(ctx context.Context, req gen.PurgeRuntimeVariantPresetRequestObject) (gen.PurgeRuntimeVariantPresetResponseObject, error) {
	v, err := h.presets.Purge(ctx, presetID(req.RuntimeVariantPresetId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeRuntimeVariantPreset200JSONResponse(presetResponse(v)), nil
}

// PartialBulkUpdateRuntimeVariantPreset updates each runtime variant preset of the items.
func (h *Handler) PartialBulkUpdateRuntimeVariantPreset(ctx context.Context, req gen.PartialBulkUpdateRuntimeVariantPresetRequestObject) (gen.PartialBulkUpdateRuntimeVariantPresetResponseObject, error) {
	items := make([]runtimevariant.PresetUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := presetUpdateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = runtimevariant.PresetUpdateItem{ID: presetID(it.Id), Input: in}
	}
	res, err := h.presets.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateRuntimeVariantPreset200JSONResponse(presetPayload(res)), nil
}

// PartialBulkPurgeRuntimeVariantPreset deletes each runtime variant preset of the ids.
func (h *Handler) PartialBulkPurgeRuntimeVariantPreset(ctx context.Context, req gen.PartialBulkPurgeRuntimeVariantPresetRequestObject) (gen.PartialBulkPurgeRuntimeVariantPresetResponseObject, error) {
	ids := make([]entity.RuntimeVariantPresetID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = presetID(id)
	}
	res, err := h.presets.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeRuntimeVariantPreset200JSONResponse(presetPayload(res)), nil
}

func presetID(id openapi_types.UUID) entity.RuntimeVariantPresetID {
	return entity.NewID[entity.RuntimeVariantPresetKind](id)
}

// jsonValue reads a JSON column as the value of the response; a column that is NULL is null.
func jsonValue(raw []byte) gen.JSON {
	if raw == nil {
		return nil
	}
	var v gen.JSON
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return v
}

// presetUpdateInput converts an update body: a field left out stays, and a description, a
// category, a display name, a default value, a version and the ui option sent as null are
// cleared.
func presetUpdateInput(b gen.UpdateRuntimeVariantPresetInput) (runtimevariant.PresetUpdateInput, error) {
	in := runtimevariant.PresetUpdateInput{
		Description: b.Description, Category: b.Category, DisplayName: b.DisplayName, DefaultValue: b.DefaultValue,
		AddedVersion: b.AddedVersion, DeprecatedVersion: b.DeprecatedVersion,
	}
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Key != nil {
		in.Key = patch.Set(*b.Key)
	}
	if b.Rank != nil {
		in.Rank = patch.Set(*b.Rank)
	}
	if b.Required != nil {
		in.Required = patch.Set(*b.Required)
	}
	if b.PresetTarget != nil {
		in.Target = patch.Set(runtimevariant.PresetTarget(*b.PresetTarget))
	}
	if b.ValueType != nil {
		in.ValueType = patch.Set(runtimevariant.PresetValueType(*b.ValueType))
	}
	switch {
	case b.UiOption.IsNull():
		in.UIOption = patch.Null[json.RawMessage]()
	case b.UiOption.IsSet():
		obj, _ := b.UiOption.Get()
		raw, err := json.Marshal(obj)
		if err != nil {
			return in, runtimevariantapi.InvalidInput(errcode.Update, "ui_option is not JSON")
		}
		in.UIOption = patch.Set(json.RawMessage(raw))
	}
	return in, nil
}

func presetResponse(v runtimevariant.Preset) gen.RuntimeVariantPreset {
	out := gen.RuntimeVariantPreset{
		Id: v.ID.UUID(), RuntimeVariantId: v.RuntimeVariantID.UUID(), Name: v.Name, Description: v.Description,
		Rank: int(v.Rank), PresetTarget: gen.PresetTarget(v.Target), ValueType: gen.PresetValueType(v.ValueType),
		DefaultValue: v.DefaultValue, Key: v.Key, Required: v.Required, AddedVersion: v.AddedVersion,
		DeprecatedVersion: v.DeprecatedVersion, Category: v.Category, DisplayName: v.DisplayName,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.UIOption != nil {
		ui := jsonValue(v.UIOption)
		out.UiOption = &ui
	}
	return out
}

func presetPage(res query.Result[runtimevariant.Preset]) gen.RuntimeVariantPresetPage {
	out := gen.RuntimeVariantPresetPage{Items: make([]gen.RuntimeVariantPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, presetResponse(v))
	}
	return out
}

func presetPayload(res query.Partial[entity.RuntimeVariantPresetID, runtimevariant.Preset]) gen.PartialBulkRuntimeVariantPresetPayload {
	out := gen.PartialBulkRuntimeVariantPresetPayload{
		Successes: make([]gen.RuntimeVariantPreset, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, presetResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: runtimevariantapi.FailureMessage(f.Err)})
	}
	return out
}

func presetOrders(keys []gen.RuntimeVariantPresetOrderBy) ([]query.Order[runtimevariant.PresetOrderField], error) {
	out := make([]query.Order[runtimevariant.PresetOrderField], 0, len(keys))
	for _, k := range keys {
		var field runtimevariant.PresetOrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = runtimevariant.PresetOrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = runtimevariant.PresetOrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = runtimevariant.PresetOrderName, *k.Name
		case k.Rank != nil:
			field, dir = runtimevariant.PresetOrderRank, *k.Rank
		case k.AddedVersion != nil:
			field, dir = runtimevariant.PresetOrderAddedVersion, *k.AddedVersion
		case k.DeprecatedVersion != nil:
			field, dir = runtimevariant.PresetOrderDeprecatedVersion, *k.DeprecatedVersion
		default:
			continue
		}
		d, err := restfilter.Direction(runtimevariantapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[runtimevariant.PresetOrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func presetBaseFilter(f gen.RuntimeVariantPresetFilter) (runtimevariant.PresetFilter, error) {
	out := runtimevariant.PresetFilter{
		EntityID:         restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		RuntimeVariantID: restfilter.UUID((*restfilter.UUIDInput)(f.RuntimeVariantId)),
		Name:             restfilter.String((*restfilter.StringInput)(f.Name)),
		Category:         restfilter.String((*restfilter.StringInput)(f.Category)),
		Key:              restfilter.String((*restfilter.StringInput)(f.Key)),
		Required:         f.Required,
		RuntimeVersion:   f.RuntimeVersion,
		CreatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	if out.Target, err = restfilter.EnumFilter[gen.PresetTarget, runtimevariant.PresetTarget](runtimevariantapi.InvalidFilter, (*restfilter.EnumInput[gen.PresetTarget])(f.PresetTarget)); err != nil {
		return out, err
	}
	out.ValueType, err = restfilter.EnumFilter[gen.PresetValueType, runtimevariant.PresetValueType](runtimevariantapi.InvalidFilter, (*restfilter.EnumInput[gen.PresetValueType])(f.ValueType))
	return out, err
}

func presetAdminFilter(f gen.AdminRuntimeVariantPresetFilter) (runtimevariant.PresetFilter, error) {
	out, err := presetBaseFilter(gen.RuntimeVariantPresetFilter{
		Category: f.Category, CreatedAt: f.CreatedAt, Id: f.Id, Key: f.Key, Name: f.Name, PresetTarget: f.PresetTarget,
		Required: f.Required, RuntimeVariantId: f.RuntimeVariantId, RuntimeVersion: f.RuntimeVersion, UpdatedAt: f.UpdatedAt,
		ValueType: f.ValueType,
	})
	if err != nil {
		return out, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	for _, m := range []struct {
		dst *[]runtimevariant.PresetFilter
		src *[]gen.AdminRuntimeVariantPresetFilter
	}{{&out.And, f.AND}, {&out.Or, f.OR}, {&out.Not, f.NOT}} {
		if m.src == nil {
			continue
		}
		list := make([]runtimevariant.PresetFilter, len(*m.src))
		for i, n := range *m.src {
			if list[i], err = presetAdminFilter(n); err != nil {
				return out, err
			}
		}
		*m.dst = list
	}
	return out, nil
}
