package containerregistriesrest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistries/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops registryapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops registryapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateContainerRegistry creates a container registry server.
func (h *Handler) AdminCreateContainerRegistry(ctx context.Context, req gen.AdminCreateContainerRegistryRequestObject) (gen.AdminCreateContainerRegistryResponseObject, error) {
	b := req.Body
	settings, err := settingsOf(errcode.Create, b.Settings)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, containerregistry.CreateInput{
		RegistryName: b.RegistryName, URL: b.Url, Type: b.Type, Settings: settings, SslVerify: b.SslVerify,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateContainerRegistry201JSONResponse(response(v)), nil
}

// GetContainerRegistry reads one container registry server.
func (h *Handler) GetContainerRegistry(ctx context.Context, req gen.GetContainerRegistryRequestObject) (gen.GetContainerRegistryResponseObject, error) {
	v, err := h.ops.Get(ctx, registryID(req.ContainerRegistryId))
	if err != nil {
		return nil, err
	}
	return gen.GetContainerRegistry200JSONResponse(response(v)), nil
}

// UpdateContainerRegistry changes the fields sent.
func (h *Handler) UpdateContainerRegistry(ctx context.Context, req gen.UpdateContainerRegistryRequestObject) (gen.UpdateContainerRegistryResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, registryID(req.ContainerRegistryId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateContainerRegistry200JSONResponse(response(v)), nil
}

// AdminSearchContainerRegistries reads one page of container registry servers.
func (h *Handler) AdminSearchContainerRegistries(ctx context.Context, req gen.AdminSearchContainerRegistriesRequestObject) (gen.AdminSearchContainerRegistriesResponseObject, error) {
	var in containerregistry.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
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
	out := gen.ContainerRegistryPage{Items: make([]gen.ContainerRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchContainerRegistries200JSONResponse(out), nil
}

// PurgeContainerRegistry is not implemented.
func (h *Handler) PurgeContainerRegistry(context.Context, gen.PurgeContainerRegistryRequestObject) (gen.PurgeContainerRegistryResponseObject, error) {
	return nil, notImplemented(errcode.Purge)
}

// PartialBulkPurgeContainerRegistry is not implemented.
func (h *Handler) PartialBulkPurgeContainerRegistry(context.Context, gen.PartialBulkPurgeContainerRegistryRequestObject) (gen.PartialBulkPurgeContainerRegistryResponseObject, error) {
	return nil, notImplemented(errcode.Purge)
}

// ListContainerRegistryTypes is not implemented.
func (h *Handler) ListContainerRegistryTypes(context.Context, gen.ListContainerRegistryTypesRequestObject) (gen.ListContainerRegistryTypesResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

func notImplemented(op errcode.Operation) error {
	return errcode.NewEntity(containerregistry.Type(), op, errcode.NotImplemented).WithMsg("the operation is not implemented")
}

func registryID(id openapi_types.UUID) entity.ContainerRegistryID {
	return entity.NewID[entity.ContainerRegistryKind](id)
}

// settingsOf converts the settings of a body. A body with none has `{}`.
func settingsOf(op errcode.Operation, v *gen.JSON) (entityext.Settings, error) {
	if v == nil {
		return entityext.Settings{}, nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return entityext.Settings{}, registryapi.InvalidInput(op, "settings is not valid JSON")
	}
	return registryapi.ParseSettings(containerregistry.Type(), op, raw)
}

// updateInput converts an update body: a field left out is omitted.
func updateInput(b gen.UpdateContainerRegistryInput) (containerregistry.UpdateInput, error) {
	var in containerregistry.UpdateInput
	if b.RegistryName != nil {
		in.RegistryName = patch.Set(*b.RegistryName)
	}
	if b.Url != nil {
		in.URL = patch.Set(*b.Url)
	}
	if b.SslVerify != nil {
		in.SslVerify = patch.Set(*b.SslVerify)
	}
	if b.Settings != nil {
		s, err := settingsOf(errcode.Update, b.Settings)
		if err != nil {
			return in, err
		}
		in.Settings = patch.Set(s)
	}
	return in, nil
}

func response(v containerregistry.Registry) gen.ContainerRegistry {
	out := gen.ContainerRegistry{
		Id:           v.ID.UUID(),
		RegistryName: v.RegistryName,
		Url:          v.URL,
		SslVerify:    v.SslVerify,
		Type:         v.Type,
		Settings:     v.Settings.JSON(),
		State:        gen.ContainerRegistryState(v.State),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if v.DesiredState != lifecycle.NoRequest {
		s := gen.ContainerRegistryDesiredState(v.DesiredState)
		out.DesiredState = &s
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ContainerRegistryOrderBy) ([]query.Order[containerregistry.OrderField], error) {
	out := make([]query.Order[containerregistry.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field containerregistry.OrderField
			dir   *gen.OrderDirection
		}{
			{containerregistry.OrderCreatedAt, k.CreatedAt}, {containerregistry.OrderUpdatedAt, k.UpdatedAt},
			{containerregistry.OrderRegistryName, k.RegistryName}, {containerregistry.OrderURL, k.Url},
			{containerregistry.OrderType, k.Type},
		} {
			if e.dir == nil {
				continue
			}
			d, err := direction(*e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[containerregistry.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

// direction converts an order direction; a value that is not asc or desc is invalid input.
func direction(dir gen.OrderDirection) (query.Direction, error) {
	switch dir {
	case gen.Asc:
		return query.Asc, nil
	case gen.Desc:
		return query.Desc, nil
	}
	return query.Asc, registryapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
}
