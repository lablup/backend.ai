package resourcepresetsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcepresetapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourcepresets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops resourcepresetapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, stores resourcepresetapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.ResourcePresets}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateResourcePreset creates a resource preset in a resource group.
func (h *Handler) CreateResourcePreset(ctx context.Context, req gen.CreateResourcePresetRequestObject) (gen.CreateResourcePresetResponseObject, error) {
	b := req.Body
	group := entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId)
	v, err := h.ops.Create(ctx, resourcepreset.CreateInput{ResourceGroupID: &group, Name: b.Name, ResourceSlots: slotsIn(b.ResourceSlots), SharedMemory: b.SharedMemory})
	if err != nil {
		return nil, err
	}
	return gen.CreateResourcePreset201JSONResponse(presetResponse(v)), nil
}

// AdminCreateResourcePreset creates a resource preset of no resource group.
func (h *Handler) AdminCreateResourcePreset(ctx context.Context, req gen.AdminCreateResourcePresetRequestObject) (gen.AdminCreateResourcePresetResponseObject, error) {
	b := req.Body
	v, err := h.ops.Create(ctx, resourcepreset.CreateInput{Name: b.Name, ResourceSlots: slotsIn(b.ResourceSlots), SharedMemory: b.SharedMemory})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateResourcePreset201JSONResponse(presetResponse(v)), nil
}

// GetResourcePreset reads one resource preset.
func (h *Handler) GetResourcePreset(ctx context.Context, req gen.GetResourcePresetRequestObject) (gen.GetResourcePresetResponseObject, error) {
	v, err := h.ops.Get(ctx, presetID(req.ResourcePresetId))
	if err != nil {
		return nil, err
	}
	return gen.GetResourcePreset200JSONResponse(presetResponse(v)), nil
}

// UpdateResourcePreset changes the fields sent.
func (h *Handler) UpdateResourcePreset(ctx context.Context, req gen.UpdateResourcePresetRequestObject) (gen.UpdateResourcePresetResponseObject, error) {
	v, err := h.ops.Update(ctx, presetID(req.ResourcePresetId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateResourcePreset200JSONResponse(presetResponse(v)), nil
}

// UpdateResourcePresetResourceGroup moves a resource preset to another resource group, or to none.
func (h *Handler) UpdateResourcePresetResourceGroup(ctx context.Context, req gen.UpdateResourcePresetResourceGroupRequestObject) (gen.UpdateResourcePresetResourceGroupResponseObject, error) {
	group := req.Body.ResourceGroupId
	if !group.IsSet() {
		return nil, resourcepresetapi.InvalidInput(errcode.Update, "resource_group_id is needed, and null moves the preset to no resource group")
	}
	in := resourcepreset.MoveInput{ID: presetID(req.ResourcePresetId)}
	if raw, ok := group.Get(); ok {
		id, err := entity.ParseID[entity.ResourceGroupKind](raw)
		if err != nil {
			return nil, resourcepresetapi.InvalidInput(errcode.Update, "resource_group_id is not a UUID")
		}
		in.ResourceGroupID = &id
	}
	v, err := h.ops.Move(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateResourcePresetResourceGroup200JSONResponse(presetResponse(v)), nil
}

// PurgeResourcePreset deletes a resource preset.
func (h *Handler) PurgeResourcePreset(ctx context.Context, req gen.PurgeResourcePresetRequestObject) (gen.PurgeResourcePresetResponseObject, error) {
	v, err := h.ops.Purge(ctx, presetID(req.ResourcePresetId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeResourcePreset200JSONResponse(presetResponse(v)), nil
}

// PartialBulkUpdateResourcePreset updates each resource preset of the items.
func (h *Handler) PartialBulkUpdateResourcePreset(ctx context.Context, req gen.PartialBulkUpdateResourcePresetRequestObject) (gen.PartialBulkUpdateResourcePresetResponseObject, error) {
	items := make([]resourcepreset.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = resourcepreset.UpdateItem{ID: presetID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateResourcePreset200JSONResponse(presetPayload(res)), nil
}

// PartialBulkPurgeResourcePreset deletes each resource preset of the ids.
func (h *Handler) PartialBulkPurgeResourcePreset(ctx context.Context, req gen.PartialBulkPurgeResourcePresetRequestObject) (gen.PartialBulkPurgeResourcePresetResponseObject, error) {
	ids := make([]entity.ResourcePresetID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = presetID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeResourcePreset200JSONResponse(presetPayload(res)), nil
}

// AdminSearchResourcePresets reads one page of resource presets.
func (h *Handler) AdminSearchResourcePresets(ctx context.Context, req gen.AdminSearchResourcePresetsRequestObject) (gen.AdminSearchResourcePresetsResponseObject, error) {
	var in resourcepreset.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = adminFilter(*b.Filter)
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchResourcePresets200JSONResponse(presetPage(res)), nil
}

// ScopedSearchResourcePresets reads one page of the resource presets of the resource groups named.
func (h *Handler) ScopedSearchResourcePresets(ctx context.Context, req gen.ScopedSearchResourcePresetsRequestObject) (gen.ScopedSearchResourcePresetsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		in.Filter = scopedFilter(*b.Filter)
	}
	groups := make([]entity.ResourceGroupID, len(b.Scope.ResourceGroupIds))
	for i, id := range b.Scope.ResourceGroupIds {
		groups[i] = entity.NewID[entity.ResourceGroupKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, groups, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchResourcePresets200JSONResponse(presetPage(res)), nil
}

// PublicSearchResourcePresets reads one page of the resource presets of no resource group.
func (h *Handler) PublicSearchResourcePresets(ctx context.Context, req gen.PublicSearchResourcePresetsRequestObject) (gen.PublicSearchResourcePresetsResponseObject, error) {
	var in resourcepreset.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = baseFilter(*b.Filter)
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchResourcePresets200JSONResponse(presetPage(res)), nil
}

// AdminAggregateResourcePresets counts the resource presets in total and for each group.
func (h *Handler) AdminAggregateResourcePresets(ctx context.Context, req gen.AdminAggregateResourcePresetsRequestObject) (gen.AdminAggregateResourcePresetsResponseObject, error) {
	in := resourcepreset.AggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			in.Filter = adminFilter(*b.Filter)
		}
		if b.GroupBy != nil && b.GroupBy.ResourceGroupId != nil {
			in.GroupBy = []query.Group[resourcepreset.GroupField]{{Field: resourcepreset.GroupResourceGroup}}
			in.WithoutNull = b.GroupBy.ResourceGroupId.IncludeNull != nil && !*b.GroupBy.ResourceGroupId.IncludeNull
		}
		if b.OrderBy != nil {
			orders, err := aggregateOrders(*b.OrderBy)
			if err != nil {
				return nil, err
			}
			in.Order = orders
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateResourcePresets200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

func presetID(id openapi_types.UUID) entity.ResourcePresetID {
	return entity.NewID[entity.ResourcePresetKind](id)
}

func slotsIn(in []gen.ResourceSlotQuantityInput) []resourcepreset.Slot {
	out := make([]resourcepreset.Slot, len(in))
	for i, s := range in {
		out[i] = resourcepreset.Slot{Name: s.SlotName, Quantity: s.Quantity}
	}
	return out
}

// updateInput converts an update body: a field left out stays, and a shared memory sent as
// null is cleared.
func updateInput(b gen.UpdateResourcePresetInput) resourcepreset.UpdateInput {
	in := resourcepreset.UpdateInput{Name: b.Name, SharedMemory: b.SharedMemory}
	if b.ResourceSlots != nil {
		in.ResourceSlots = patch.Set(slotsIn(*b.ResourceSlots))
	}
	return in
}

func presetResponse(v resourcepreset.ResourcePreset) gen.ResourcePreset {
	out := gen.ResourcePreset{
		Id: v.ID.UUID(), Name: v.Name, SharedMemory: v.SharedMemory, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ResourceSlots: make([]gen.ResourceSlotQuantity, len(v.ResourceSlots)),
	}
	for i, s := range v.ResourceSlots {
		out.ResourceSlots[i] = gen.ResourceSlotQuantity{SlotName: s.Name, Quantity: s.Quantity}
	}
	if v.ResourceGroupID != nil {
		id := v.ResourceGroupID.UUID()
		out.ResourceGroupId = &id
	}
	return out
}

func presetPage(res query.Result[resourcepreset.ResourcePreset]) gen.ResourcePresetPage {
	out := gen.ResourcePresetPage{Items: make([]gen.ResourcePreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, presetResponse(v))
	}
	return out
}

func presetPayload(res query.Partial[entity.ResourcePresetID, resourcepreset.ResourcePreset]) gen.PartialBulkResourcePresetPayload {
	out := gen.PartialBulkResourcePresetPayload{
		Successes: make([]gen.ResourcePreset, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, presetResponse(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: resourcepresetapi.FailureMessage(f.Err)})
	}
	return out
}

func searchInput(limit, offset *int, orderBy *[]gen.ResourcePresetOrderBy) (resourcepreset.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return resourcepreset.SearchInput{}, err
	}
	in := resourcepreset.SearchInput{Page: page}
	if orderBy != nil {
		if in.Order, err = presetOrders(*orderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}

func presetOrders(keys []gen.ResourcePresetOrderBy) ([]query.Order[resourcepreset.OrderField], error) {
	out := make([]query.Order[resourcepreset.OrderField], 0, len(keys))
	for _, k := range keys {
		var field resourcepreset.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = resourcepreset.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = resourcepreset.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(resourcepresetapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[resourcepreset.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func aggregateOrders(keys []gen.ResourcePresetAggregateOrderBy) ([]query.Order[resourcepreset.AggregatePart], error) {
	out := make([]query.Order[resourcepreset.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part resourcepreset.AggregatePart
			dir  *gen.OrderDirection
		}{{resourcepreset.PartResourceGroup, k.ResourceGroupId}, {resourcepreset.PartCount, k.Count}} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(resourcepresetapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[resourcepreset.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateResult(groups []query.Group[resourcepreset.GroupField], res query.AggregateResult) gen.ResourcePresetAggregate {
	out := gen.ResourcePresetAggregate{
		Total:  gen.ResourcePresetAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ResourcePresetAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		var key gen.ResourcePresetGroupKey
		for i, f := range groups {
			if f.Field != resourcepreset.GroupResourceGroup {
				continue
			}
			if g.Keys[i].UUID == nil {
				key.ResourceGroupId = patch.Null[string]()
			} else {
				key.ResourceGroupId = patch.Set(g.Keys[i].UUID.String())
			}
		}
		out.Groups = append(out.Groups, gen.ResourcePresetAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

func baseFilter(f gen.ResourcePresetFilter) resourcepreset.Filter {
	return resourcepreset.Filter{
		EntityID:        restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:            restfilter.String((*restfilter.StringInput)(f.Name)),
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		CreatedAt:       restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminFilter(f gen.AdminResourcePresetFilter) resourcepreset.Filter {
	out := baseFilter(gen.ResourcePresetFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name, ResourceGroupId: f.ResourceGroupId})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	out.And, out.Or, out.Not = adminNested(f.AND), adminNested(f.OR), adminNested(f.NOT)
	return out
}

func adminNested(list *[]gen.AdminResourcePresetFilter) []resourcepreset.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourcepreset.Filter, len(*list))
	for i, f := range *list {
		out[i] = adminFilter(f)
	}
	return out
}

func scopedFilter(f gen.ScopedResourcePresetFilter) resourcepreset.Filter {
	out := baseFilter(gen.ResourcePresetFilter{CreatedAt: f.CreatedAt, Id: f.Id, Name: f.Name, ResourceGroupId: f.ResourceGroupId})
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	out.And, out.Or, out.Not = scopedNested(f.AND), scopedNested(f.OR), scopedNested(f.NOT)
	return out
}

func scopedNested(list *[]gen.ScopedResourcePresetFilter) []resourcepreset.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourcepreset.Filter, len(*list))
	for i, f := range *list {
		out[i] = scopedFilter(f)
	}
	return out
}
