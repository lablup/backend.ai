package storagenamespacesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/storagenamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagenamespaceapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops storagenamespaceapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops storagenamespaceapi.Ops, v *validate.Validator) {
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

// AdminCreateStorageNamespace creates a storage namespace.
func (h *Handler) AdminCreateStorageNamespace(ctx context.Context, req gen.AdminCreateStorageNamespaceRequestObject) (gen.AdminCreateStorageNamespaceResponseObject, error) {
	v, err := h.ops.Create(ctx, storagenamespace.CreateInput{
		ArtifactStorageID: entity.NewID[entity.ArtifactStorageKind](req.Body.ArtifactStorageId),
		Namespace:         req.Body.Namespace,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateStorageNamespace201JSONResponse(response(v)), nil
}

// GetStorageNamespace reads one storage namespace.
func (h *Handler) GetStorageNamespace(ctx context.Context, req gen.GetStorageNamespaceRequestObject) (gen.GetStorageNamespaceResponseObject, error) {
	v, err := h.ops.Get(ctx, namespaceID(req.StorageNamespaceId))
	if err != nil {
		return nil, err
	}
	return gen.GetStorageNamespace200JSONResponse(response(v)), nil
}

// PurgeStorageNamespace deletes a storage namespace in the request.
func (h *Handler) PurgeStorageNamespace(ctx context.Context, req gen.PurgeStorageNamespaceRequestObject) (gen.PurgeStorageNamespaceResponseObject, error) {
	v, err := h.ops.Purge(ctx, namespaceID(req.StorageNamespaceId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeStorageNamespace200JSONResponse(response(v)), nil
}

// PartialBulkPurgeStorageNamespace purges each namespace of the ids.
func (h *Handler) PartialBulkPurgeStorageNamespace(ctx context.Context, req gen.PartialBulkPurgeStorageNamespaceRequestObject) (gen.PartialBulkPurgeStorageNamespaceResponseObject, error) {
	ids := make([]entity.StorageNamespaceID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = namespaceID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkStorageNamespacePayload{
		Successes: make([]gen.StorageNamespace, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: storagenamespaceapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeStorageNamespace200JSONResponse(out), nil
}

// AdminSearchStorageNamespaces reads one page of storage namespaces.
func (h *Handler) AdminSearchStorageNamespaces(ctx context.Context, req gen.AdminSearchStorageNamespacesRequestObject) (gen.AdminSearchStorageNamespacesResponseObject, error) {
	var in storagenamespace.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = globalFilter(*b.Filter)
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
	out := gen.StorageNamespacePage{Items: make([]gen.StorageNamespace, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchStorageNamespaces200JSONResponse(out), nil
}

func namespaceID(id openapi_types.UUID) entity.StorageNamespaceID {
	return entity.NewID[entity.StorageNamespaceKind](id)
}

func response(v storagenamespace.Namespace) gen.StorageNamespace {
	return gen.StorageNamespace{
		Id:                v.ID.UUID(),
		ArtifactStorageId: v.ArtifactStorageID.UUID(),
		Namespace:         v.Namespace,
		CreatedAt:         v.CreatedAt,
		UpdatedAt:         v.UpdatedAt,
	}
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.StorageNamespaceOrderBy) ([]query.Order[storagenamespace.OrderField], error) {
	out := make([]query.Order[storagenamespace.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field storagenamespace.OrderField
			dir   *gen.OrderDirection
		}{
			{storagenamespace.OrderCreatedAt, k.CreatedAt}, {storagenamespace.OrderUpdatedAt, k.UpdatedAt},
			{storagenamespace.OrderNamespace, k.Namespace},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(storagenamespaceapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[storagenamespace.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
