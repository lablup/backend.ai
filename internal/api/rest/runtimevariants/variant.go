package runtimevariantsrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/runtimevariants/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/runtimevariantapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// AdminCreateRuntimeVariant creates a runtime variant.
func (h *Handler) AdminCreateRuntimeVariant(ctx context.Context, req gen.AdminCreateRuntimeVariantRequestObject) (gen.AdminCreateRuntimeVariantResponseObject, error) {
	v, err := h.variants.Create(ctx, runtimevariant.VariantCreateInput{Name: req.Body.Name, Description: req.Body.Description, MetricsEndpoint: metricsEndpoint(req.Body.MetricsEndpoint)})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateRuntimeVariant201JSONResponse(variantResponse(v)), nil
}

// GetRuntimeVariant reads one runtime variant.
func (h *Handler) GetRuntimeVariant(ctx context.Context, req gen.GetRuntimeVariantRequestObject) (gen.GetRuntimeVariantResponseObject, error) {
	v, err := h.variants.Get(ctx, variantID(req.RuntimeVariantId))
	if err != nil {
		return nil, err
	}
	return gen.GetRuntimeVariant200JSONResponse(variantResponse(v)), nil
}

// PublicSearchRuntimeVariants reads one page of runtime variants for any account.
func (h *Handler) PublicSearchRuntimeVariants(ctx context.Context, req gen.PublicSearchRuntimeVariantsRequestObject) (gen.PublicSearchRuntimeVariantsResponseObject, error) {
	var in runtimevariant.VariantSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = variantBaseFilter(*b.Filter)
		}
		if b.OrderBy != nil {
			if in.Order, err = variantOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.variants.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchRuntimeVariants200JSONResponse(variantPage(res)), nil
}

// AdminSearchRuntimeVariants reads one page of runtime variants.
func (h *Handler) AdminSearchRuntimeVariants(ctx context.Context, req gen.AdminSearchRuntimeVariantsRequestObject) (gen.AdminSearchRuntimeVariantsResponseObject, error) {
	var in runtimevariant.VariantSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = variantAdminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = variantOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.variants.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchRuntimeVariants200JSONResponse(variantPage(res)), nil
}

// UpdateRuntimeVariant changes the fields sent.
func (h *Handler) UpdateRuntimeVariant(ctx context.Context, req gen.UpdateRuntimeVariantRequestObject) (gen.UpdateRuntimeVariantResponseObject, error) {
	v, err := h.variants.Update(ctx, variantID(req.RuntimeVariantId), variantUpdateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateRuntimeVariant200JSONResponse(variantResponse(v)), nil
}

// PurgeRuntimeVariant deletes a runtime variant and its presets.
func (h *Handler) PurgeRuntimeVariant(ctx context.Context, req gen.PurgeRuntimeVariantRequestObject) (gen.PurgeRuntimeVariantResponseObject, error) {
	v, err := h.variants.Purge(ctx, variantID(req.RuntimeVariantId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeRuntimeVariant200JSONResponse(variantResponse(v)), nil
}

// PartialBulkUpdateRuntimeVariant updates each runtime variant of the items.
func (h *Handler) PartialBulkUpdateRuntimeVariant(ctx context.Context, req gen.PartialBulkUpdateRuntimeVariantRequestObject) (gen.PartialBulkUpdateRuntimeVariantResponseObject, error) {
	items := make([]runtimevariant.VariantUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = runtimevariant.VariantUpdateItem{ID: variantID(it.Id), Input: variantUpdateInput(*it.Input)}
	}
	res, err := h.variants.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateRuntimeVariant200JSONResponse(variantPayload(res)), nil
}

// PartialBulkPurgeRuntimeVariant deletes each runtime variant of the ids.
func (h *Handler) PartialBulkPurgeRuntimeVariant(ctx context.Context, req gen.PartialBulkPurgeRuntimeVariantRequestObject) (gen.PartialBulkPurgeRuntimeVariantResponseObject, error) {
	ids := make([]entity.RuntimeVariantID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = variantID(id)
	}
	res, err := h.variants.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeRuntimeVariant200JSONResponse(variantPayload(res)), nil
}

func variantID(id openapi_types.UUID) entity.RuntimeVariantID {
	return entity.NewID[entity.RuntimeVariantKind](id)
}

// variantUpdateInput converts an update body: a field left out stays, and a description sent
// as null is cleared.
func variantUpdateInput(b gen.UpdateRuntimeVariantInput) runtimevariant.VariantUpdateInput {
	in := runtimevariant.VariantUpdateInput{Description: b.Description}
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	switch m, ok := b.MetricsEndpoint.Get(); {
	case ok:
		in.MetricsEndpoint = patch.Set(runtimevariantapi.MetricsEndpoint(m.Port, m.Path))
	case b.MetricsEndpoint.IsNull():
		in.MetricsEndpoint = patch.Null[metricsendpoint.Endpoint]()
	}
	return in
}

func metricsEndpoint(m *gen.RuntimeVariantMetricsEndpointInput) *metricsendpoint.Endpoint {
	if m == nil {
		return nil
	}
	out := runtimevariantapi.MetricsEndpoint(m.Port, m.Path)
	return &out
}

func variantResponse(v runtimevariant.Variant) gen.RuntimeVariant {
	out := gen.RuntimeVariant{
		Id: v.ID.UUID(), Name: v.Name, Description: v.Description, ReadsVfolderConfigFiles: v.ReadsVfolderConfigFiles,
		DefaultModelDefinition: jsonValue(v.DefaultModelDefinition), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if m := v.MetricsEndpoint; m != nil {
		out.MetricsEndpoint = &gen.RuntimeVariantMetricsEndpoint{Port: int(m.Port), Path: m.Path}
	}
	return out
}

func variantPage(res query.Result[runtimevariant.Variant]) gen.RuntimeVariantPage {
	out := gen.RuntimeVariantPage{Items: make([]gen.RuntimeVariant, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, variantResponse(v))
	}
	return out
}

func variantPayload(res query.Partial[entity.RuntimeVariantID, runtimevariant.Variant]) gen.PartialBulkRuntimeVariantPayload {
	out := gen.PartialBulkRuntimeVariantPayload{
		Successes: make([]gen.RuntimeVariant, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, variantResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: runtimevariantapi.FailureMessage(f.Err)})
	}
	return out
}

func variantOrders(keys []gen.RuntimeVariantOrderBy) ([]query.Order[runtimevariant.VariantOrderField], error) {
	out := make([]query.Order[runtimevariant.VariantOrderField], 0, len(keys))
	for _, k := range keys {
		var field runtimevariant.VariantOrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = runtimevariant.VariantOrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = runtimevariant.VariantOrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = runtimevariant.VariantOrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(runtimevariantapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[runtimevariant.VariantOrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func variantBaseFilter(f gen.RuntimeVariantFilter) runtimevariant.VariantFilter {
	return runtimevariant.VariantFilter{
		EntityID:                restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:                    restfilter.String((*restfilter.StringInput)(f.Name)),
		Description:             restfilter.String((*restfilter.StringInput)(f.Description)),
		ReadsVfolderConfigFiles: f.ReadsVfolderConfigFiles,
		CreatedAt:               restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt:               restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
}

func variantAdminFilter(f gen.AdminRuntimeVariantFilter) (runtimevariant.VariantFilter, error) {
	out := variantBaseFilter(gen.RuntimeVariantFilter{
		CreatedAt: f.CreatedAt, Description: f.Description, Id: f.Id, Name: f.Name,
		ReadsVfolderConfigFiles: f.ReadsVfolderConfigFiles, UpdatedAt: f.UpdatedAt,
	})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if f.Presets != nil {
		rel, err := presetRelation(*f.Presets)
		if err != nil {
			return out, err
		}
		out.Presets = &rel
	}
	for _, m := range []struct {
		dst *[]runtimevariant.VariantFilter
		src *[]gen.AdminRuntimeVariantFilter
	}{{&out.And, f.AND}, {&out.Or, f.OR}, {&out.Not, f.NOT}} {
		if m.src == nil {
			continue
		}
		list := make([]runtimevariant.VariantFilter, len(*m.src))
		for i, n := range *m.src {
			c, err := variantAdminFilter(n)
			if err != nil {
				return out, err
			}
			list[i] = c
		}
		*m.dst = list
	}
	return out, nil
}

func presetRelation(f gen.RuntimeVariantPresetRelationFilter) (runtimevariant.PresetRelationFilter, error) {
	out := runtimevariant.PresetRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **runtimevariant.PresetFilter
		src *gen.RuntimeVariantPresetFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c, err := presetBaseFilter(*m.src)
		if err != nil {
			return out, err
		}
		*m.dst = &c
	}
	return out, nil
}
