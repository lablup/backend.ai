package storagebackendsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/storagebackends/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagebackendapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops storagebackendapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops storagebackendapi.Ops, v *validate.Validator) {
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

// GetStorageBackend reads one storage backend.
func (h *Handler) GetStorageBackend(ctx context.Context, req gen.GetStorageBackendRequestObject) (gen.GetStorageBackendResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewID[entity.StorageBackendKind](req.StorageBackendId))
	if err != nil {
		return nil, err
	}
	return gen.GetStorageBackend200JSONResponse(response(v)), nil
}

// AdminSearchStorageBackends reads one page of storage backends.
func (h *Handler) AdminSearchStorageBackends(ctx context.Context, req gen.AdminSearchStorageBackendsRequestObject) (gen.AdminSearchStorageBackendsResponseObject, error) {
	var in storagebackend.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = backendFilter(*b.Filter)
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy, storagebackendapi.InvalidFilter, backendOrder); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.StorageBackendPage{Items: make([]gen.StorageBackend, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchStorageBackends200JSONResponse(out), nil
}

// AdminSearchStorageBackendTypes reads one page of storage backend types.
func (h *Handler) AdminSearchStorageBackendTypes(ctx context.Context, req gen.AdminSearchStorageBackendTypesRequestObject) (gen.AdminSearchStorageBackendTypesResponseObject, error) {
	var in storagebackend.TypeSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = typeFilter(*b.Filter)
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy, storagebackendapi.InvalidTypeFilter, typeOrder); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.SearchTypes(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.StorageBackendTypePage{Items: make([]gen.StorageBackendType, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, typeResponse(v))
	}
	return gen.AdminSearchStorageBackendTypes200JSONResponse(out), nil
}

func response(v storagebackend.Backend) gen.StorageBackend {
	return gen.StorageBackend{
		Id:                   v.ID.UUID(),
		Name:                 v.Name,
		StorageBackendTypeId: v.StorageBackendTypeID.UUID(),
		CreatedAt:            v.CreatedAt,
		UpdatedAt:            v.UpdatedAt,
	}
}

func typeResponse(v storagebackend.BackendType) gen.StorageBackendType {
	caps := v.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return gen.StorageBackendType{
		Id:           v.ID.UUID(),
		Name:         v.Name,
		Capabilities: caps,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
}

// directed is the three order directions of an order key of the backend and the type: the
// generated key types are identical.
type directed struct {
	createdAt, updatedAt, name *gen.OrderDirection
}

func backendOrder(k gen.StorageBackendOrderBy) directed {
	return directed{k.CreatedAt, k.UpdatedAt, k.Name}
}

func typeOrder(k gen.StorageBackendTypeOrderBy) directed {
	return directed{k.CreatedAt, k.UpdatedAt, k.Name}
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders[K any](keys []K, invalid restfilter.Invalid, dirs func(K) directed) ([]query.Order[storagebackend.OrderField], error) {
	out := make([]query.Order[storagebackend.OrderField], 0, len(keys))
	for _, k := range keys {
		d := dirs(k)
		for _, e := range []struct {
			field storagebackend.OrderField
			dir   *gen.OrderDirection
		}{
			{storagebackend.OrderCreatedAt, d.createdAt}, {storagebackend.OrderUpdatedAt, d.updatedAt},
			{storagebackend.OrderName, d.name},
		} {
			if e.dir == nil {
				continue
			}
			dir, err := restfilter.Direction(invalid, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[storagebackend.OrderField]{Field: e.field, Direction: dir})
		}
	}
	return out, nil
}
