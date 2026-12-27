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
