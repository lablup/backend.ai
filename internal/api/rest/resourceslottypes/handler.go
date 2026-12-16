package resourceslottypesrest

import (
	"context"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourceslottypeapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourceslottypes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops resourceslottypeapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops resourceslottypeapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops},
		[]gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  problem.RequestError,
			ResponseErrorHandlerFunc: problem.ResponseError,
		})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateResourceSlotType creates a resource slot type.
func (h *Handler) AdminCreateResourceSlotType(ctx context.Context, req gen.AdminCreateResourceSlotTypeRequestObject) (gen.AdminCreateResourceSlotTypeResponseObject, error) {
	b := req.Body
	if !b.SlotType.Valid() {
		return nil, resourceslottypeapi.InvalidInput(errcode.Create, fmt.Sprintf("%q is not a slot type", string(b.SlotType)))
	}
	v, err := h.ops.Create(ctx, resourceslottype.CreateInput{
		SlotName: b.SlotName, SlotType: resourceslottype.Kind(b.SlotType),
		Required: b.Required, Enabled: b.Enabled,
		DisplayName: b.DisplayName, Description: b.Description, DisplayUnit: b.DisplayUnit, DisplayIcon: b.DisplayIcon,
		NumberFormatBinary: b.NumberFormatBinary, NumberFormatRoundLength: b.NumberFormatRoundLength, Rank: b.Rank,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateResourceSlotType201JSONResponse(response(v)), nil
}

// GetResourceSlotType reads one resource slot type.
func (h *Handler) GetResourceSlotType(ctx context.Context, req gen.GetResourceSlotTypeRequestObject) (gen.GetResourceSlotTypeResponseObject, error) {
	v, err := h.ops.Get(ctx, slotTypeID(req.ResourceSlotTypeId))
	if err != nil {
		return nil, err
	}
	return gen.GetResourceSlotType200JSONResponse(response(v)), nil
}

// PublicSearchResourceSlotTypes reads one page of resource slot types for any account.
func (h *Handler) PublicSearchResourceSlotTypes(ctx context.Context, req gen.PublicSearchResourceSlotTypesRequestObject) (gen.PublicSearchResourceSlotTypesResponseObject, error) {
	var in resourceslottype.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = baseFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchResourceSlotTypes200JSONResponse(page(res)), nil
}

// AdminSearchResourceSlotTypes reads one page of resource slot types.
func (h *Handler) AdminSearchResourceSlotTypes(ctx context.Context, req gen.AdminSearchResourceSlotTypesRequestObject) (gen.AdminSearchResourceSlotTypesResponseObject, error) {
	var in resourceslottype.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchResourceSlotTypes200JSONResponse(page(res)), nil
}

// AdminAggregateResourceSlotTypes counts the resource slot types in total and by group.
func (h *Handler) AdminAggregateResourceSlotTypes(ctx context.Context, req gen.AdminAggregateResourceSlotTypesRequestObject) (gen.AdminAggregateResourceSlotTypesResponseObject, error) {
	var in resourceslottype.AggregateInput
	if b := req.Body; b != nil {
		var err error
		in.Limit = b.Limit
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if in.GroupBy, err = groups(b.GroupBy); err != nil {
			return nil, err
		}
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ResourceSlotTypeAggregate{
		Total:  gen.ResourceSlotTypeAggregateValues{Count: res.Total.Count},
		Groups: make([]gen.ResourceSlotTypeAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, gen.ResourceSlotTypeAggregateGroup{Count: g.Values.Count, Key: groupKey(in.GroupBy, g.Keys)})
	}
	return gen.AdminAggregateResourceSlotTypes200JSONResponse(out), nil
}

// UpdateResourceSlotType changes the fields sent.
func (h *Handler) UpdateResourceSlotType(ctx context.Context, req gen.UpdateResourceSlotTypeRequestObject) (gen.UpdateResourceSlotTypeResponseObject, error) {
	v, err := h.ops.Update(ctx, slotTypeID(req.ResourceSlotTypeId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateResourceSlotType200JSONResponse(response(v)), nil
}

// PurgeResourceSlotType deletes a resource slot type.
func (h *Handler) PurgeResourceSlotType(ctx context.Context, req gen.PurgeResourceSlotTypeRequestObject) (gen.PurgeResourceSlotTypeResponseObject, error) {
	v, err := h.ops.Purge(ctx, slotTypeID(req.ResourceSlotTypeId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeResourceSlotType200JSONResponse(response(v)), nil
}

// PartialBulkUpdateResourceSlotType updates each resource slot type of the items.
func (h *Handler) PartialBulkUpdateResourceSlotType(ctx context.Context, req gen.PartialBulkUpdateResourceSlotTypeRequestObject) (gen.PartialBulkUpdateResourceSlotTypeResponseObject, error) {
	items := make([]resourceslottype.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = resourceslottype.UpdateItem{ID: slotTypeID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateResourceSlotType200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeResourceSlotType deletes each resource slot type of the ids.
func (h *Handler) PartialBulkPurgeResourceSlotType(ctx context.Context, req gen.PartialBulkPurgeResourceSlotTypeRequestObject) (gen.PartialBulkPurgeResourceSlotTypeResponseObject, error) {
	ids := make([]entity.ResourceSlotTypeID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = slotTypeID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeResourceSlotType200JSONResponse(payload(res)), nil
}

func slotTypeID(id openapi_types.UUID) entity.ResourceSlotTypeID {
	return entity.NewID[entity.ResourceSlotTypeKind](id)
}

func updateInput(b gen.UpdateResourceSlotTypeInput) resourceslottype.UpdateInput {
	return resourceslottype.UpdateInput{
		Required: b.Required, Enabled: b.Enabled,
		DisplayName: b.DisplayName, Description: b.Description, DisplayUnit: b.DisplayUnit, DisplayIcon: b.DisplayIcon,
		NumberFormatBinary: b.NumberFormatBinary, NumberFormatRoundLength: b.NumberFormatRoundLength, Rank: b.Rank,
	}
}

func response(v resourceslottype.ResourceSlotType) gen.ResourceSlotType {
	return gen.ResourceSlotType{
		Id: v.ID.UUID(), SlotName: v.SlotName, SlotType: gen.ResourceSlotKind(v.SlotType),
		Required: v.Required, Enabled: v.Enabled,
		DisplayName: v.DisplayName, Description: v.Description, DisplayUnit: v.DisplayUnit, DisplayIcon: v.DisplayIcon,
		NumberFormatBinary: v.NumberFormatBinary, NumberFormatRoundLength: int(v.NumberFormatRoundLength), Rank: int(v.Rank),
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func page(res query.Result[resourceslottype.ResourceSlotType]) gen.ResourceSlotTypePage {
	out := gen.ResourceSlotTypePage{Items: make([]gen.ResourceSlotType, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType]) gen.PartialBulkResourceSlotTypePayload {
	out := gen.PartialBulkResourceSlotTypePayload{
		Successes: make([]gen.ResourceSlotType, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: resourceslottypeapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.ResourceSlotTypeOrderBy) ([]query.Order[resourceslottype.OrderField], error) {
	out := make([]query.Order[resourceslottype.OrderField], 0, len(keys))
	for _, k := range keys {
		var field resourceslottype.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = resourceslottype.OrderCreatedAt, *k.CreatedAt
		case k.SlotName != nil:
			field, dir = resourceslottype.OrderSlotName, *k.SlotName
		case k.Rank != nil:
			field, dir = resourceslottype.OrderRank, *k.Rank
		default:
			continue
		}
		d, err := restfilter.Direction(resourceslottypeapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[resourceslottype.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func aggregateOrders(keys []gen.ResourceSlotTypeAggregateOrderBy) ([]query.Order[resourceslottype.AggregatePart], error) {
	out := make([]query.Order[resourceslottype.AggregatePart], 0, len(keys))
	for _, k := range keys {
		var part resourceslottype.AggregatePart
		var dir gen.OrderDirection
		switch {
		case k.SlotType != nil:
			part, dir = resourceslottype.PartSlotType, *k.SlotType
		case k.Enabled != nil:
			part, dir = resourceslottype.PartEnabled, *k.Enabled
		case k.Count != nil:
			part, dir = resourceslottype.PartCount, *k.Count
		default:
			continue
		}
		d, err := restfilter.Direction(resourceslottypeapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[resourceslottype.AggregatePart]{Field: part, Direction: d})
	}
	return out, nil
}

// groups converts the group fields a request sets.
func groups(g *gen.ResourceSlotTypeGroupBy) ([]query.Group[resourceslottype.GroupField], error) {
	if g == nil {
		return nil, nil
	}
	var out []query.Group[resourceslottype.GroupField]
	if g.SlotType != nil {
		if g.SlotType.IncludeEmpty != nil && *g.SlotType.IncludeEmpty {
			return nil, resourceslottypeapi.InvalidFilter(resourceslottypeapi.UnsupportedIncludeEmpty)
		}
		out = append(out, query.Group[resourceslottype.GroupField]{Field: resourceslottype.GroupSlotType})
	}
	if g.Enabled != nil {
		out = append(out, query.Group[resourceslottype.GroupField]{Field: resourceslottype.GroupEnabled})
	}
	return out, nil
}

// groupKey puts the keys of a group on the fields of the request; a field not in the request
// is left out.
func groupKey(groups []query.Group[resourceslottype.GroupField], keys []query.GroupKey) gen.ResourceSlotTypeGroupKey {
	var out gen.ResourceSlotTypeGroupKey
	for i, g := range groups {
		switch {
		case g.Field == resourceslottype.GroupSlotType && keys[i].Text != nil:
			out.SlotType = patch.Set(*keys[i].Text)
		case g.Field == resourceslottype.GroupEnabled && keys[i].Bool != nil:
			out.Enabled = patch.Set(*keys[i].Bool)
		}
	}
	return out
}

func adminFilter(f gen.AdminResourceSlotTypeFilter) (resourceslottype.Filter, error) {
	out, err := baseFilter(gen.ResourceSlotTypeFilter{
		DisplayName: f.DisplayName, Enabled: f.Enabled, Id: f.Id, Required: f.Required, SlotName: f.SlotName, SlotType: f.SlotType,
	})
	if err != nil {
		return out, err
	}
	out.Labels = labels(f.Labels)
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT)
	return out, err
}

func nested(list *[]gen.AdminResourceSlotTypeFilter) ([]resourceslottype.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourceslottype.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func baseFilter(f gen.ResourceSlotTypeFilter) (resourceslottype.Filter, error) {
	kind, err := restfilter.EnumFilter[gen.ResourceSlotKind, resourceslottype.Kind](resourceslottypeapi.InvalidFilter,
		(*restfilter.EnumInput[gen.ResourceSlotKind])(f.SlotType))
	if err != nil {
		return resourceslottype.Filter{}, err
	}
	return resourceslottype.Filter{
		EntityID:    restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		SlotName:    restfilter.String((*restfilter.StringInput)(f.SlotName)),
		SlotType:    kind,
		DisplayName: restfilter.String((*restfilter.StringInput)(f.DisplayName)),
		Enabled:     f.Enabled,
		Required:    f.Required,
	}, nil
}

// labels converts the labels filter with the shared converter.
func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Some: labelInput(f.Some), Every: labelInput(f.Every), None: labelInput(f.None), Exists: f.Exists,
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}
