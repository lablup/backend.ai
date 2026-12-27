package devicemodelsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/devicemodelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/devicemodels/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	domainentity "github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops devicemodelapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops devicemodelapi.Ops, v *validate.Validator) {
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

// GetDeviceModel reads one device model.
func (h *Handler) GetDeviceModel(ctx context.Context, req gen.GetDeviceModelRequestObject) (gen.GetDeviceModelResponseObject, error) {
	v, err := h.ops.Get(ctx, deviceModelID(req.DeviceModelId))
	if err != nil {
		return nil, err
	}
	return gen.GetDeviceModel200JSONResponse(response(v)), nil
}

// PublicSearchDeviceModels reads one page of the device models every user may read.
func (h *Handler) PublicSearchDeviceModels(ctx context.Context, req gen.PublicSearchDeviceModelsRequestObject) (gen.PublicSearchDeviceModelsResponseObject, error) {
	var in devicemodel.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = baseFilter(*b.Filter)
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
	return gen.PublicSearchDeviceModels200JSONResponse(page(res)), nil
}

// AdminSearchDeviceModels reads one page of device models.
func (h *Handler) AdminSearchDeviceModels(ctx context.Context, req gen.AdminSearchDeviceModelsRequestObject) (gen.AdminSearchDeviceModelsResponseObject, error) {
	var in devicemodel.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = adminFilter(*b.Filter)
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
	return gen.AdminSearchDeviceModels200JSONResponse(page(res)), nil
}

// UpdateDeviceModel changes the fields sent.
func (h *Handler) UpdateDeviceModel(ctx context.Context, req gen.UpdateDeviceModelRequestObject) (gen.UpdateDeviceModelResponseObject, error) {
	v, err := h.ops.Update(ctx, deviceModelID(req.DeviceModelId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateDeviceModel200JSONResponse(response(v)), nil
}

// PurgeDeviceModel deletes a device model.
func (h *Handler) PurgeDeviceModel(ctx context.Context, req gen.PurgeDeviceModelRequestObject) (gen.PurgeDeviceModelResponseObject, error) {
	v, err := h.ops.Purge(ctx, deviceModelID(req.DeviceModelId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDeviceModel200JSONResponse(response(v)), nil
}

// PartialBulkUpdateDeviceModel updates each device model of the items.
func (h *Handler) PartialBulkUpdateDeviceModel(ctx context.Context, req gen.PartialBulkUpdateDeviceModelRequestObject) (gen.PartialBulkUpdateDeviceModelResponseObject, error) {
	items := make([]devicemodel.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = devicemodel.UpdateItem{ID: deviceModelID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateDeviceModel200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeDeviceModel deletes each device model of the ids.
func (h *Handler) PartialBulkPurgeDeviceModel(ctx context.Context, req gen.PartialBulkPurgeDeviceModelRequestObject) (gen.PartialBulkPurgeDeviceModelResponseObject, error) {
	ids := make([]devicemodelentity.DeviceModelID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = deviceModelID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeDeviceModel200JSONResponse(payload(res)), nil
}

// MergeDeviceModels merges one device model into another.
func (h *Handler) MergeDeviceModels(ctx context.Context, req gen.MergeDeviceModelsRequestObject) (gen.MergeDeviceModelsResponseObject, error) {
	v, err := h.ops.Merge(ctx, devicemodel.MergeInput{TargetID: deviceModelID(req.Body.TargetId), SourceID: deviceModelID(req.Body.SourceId)})
	if err != nil {
		return nil, err
	}
	return gen.MergeDeviceModels200JSONResponse(response(v)), nil
}

func updateInput(b gen.UpdateDeviceModelInput) devicemodel.UpdateInput {
	return devicemodel.UpdateInput{DisplayName: b.DisplayName, Vendor: b.Vendor, Generation: b.Generation}
}

func payload(res query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]) gen.PartialBulkDeviceModelPayload {
	out := gen.PartialBulkDeviceModelPayload{
		Successes: make([]gen.DeviceModel, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: devicemodelapi.FailureMessage(f.Err)})
	}
	return out
}

func deviceModelID(id openapi_types.UUID) devicemodelentity.DeviceModelID {
	return domainentity.NewID[devicemodelentity.Kind](id)
}

func response(v devicemodel.DeviceModel) gen.DeviceModel {
	return gen.DeviceModel{
		Id: v.ID.UUID(), Vendor: v.Vendor, DisplayName: v.DisplayName, Generation: v.Generation, Memory: v.Memory,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func page(res query.Result[devicemodel.DeviceModel]) gen.DeviceModelPage {
	out := gen.DeviceModelPage{Items: make([]gen.DeviceModel, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func orders(keys []gen.DeviceModelOrderBy) ([]query.Order[devicemodel.OrderField], error) {
	out := make([]query.Order[devicemodel.OrderField], 0, len(keys))
	for _, k := range keys {
		var field devicemodel.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = devicemodel.OrderCreatedAt, *k.CreatedAt
		case k.DisplayName != nil:
			field, dir = devicemodel.OrderDisplayName, *k.DisplayName
		case k.UpdatedAt != nil:
			field, dir = devicemodel.OrderUpdatedAt, *k.UpdatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(devicemodelapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[devicemodel.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func adminFilter(f gen.AdminDeviceModelFilter) devicemodel.Filter {
	out := baseFilter(gen.DeviceModelFilter{DisplayName: f.DisplayName, Generation: f.Generation, Id: f.Id, Vendor: f.Vendor})
	out.And, out.Or, out.Not = nested(f.AND), nested(f.OR), nested(f.NOT)
	return out
}

func nested(list *[]gen.AdminDeviceModelFilter) []devicemodel.Filter {
	if list == nil {
		return nil
	}
	out := make([]devicemodel.Filter, len(*list))
	for i, f := range *list {
		out[i] = adminFilter(f)
	}
	return out
}

func baseFilter(f gen.DeviceModelFilter) devicemodel.Filter {
	return devicemodel.Filter{
		EntityID:    restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		DisplayName: restfilter.String((*restfilter.StringInput)(f.DisplayName)),
		Vendor:      restfilter.String((*restfilter.StringInput)(f.Vendor)),
		Generation:  restfilter.String((*restfilter.StringInput)(f.Generation)),
	}
}
