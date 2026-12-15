package containerregistrynamespacesrest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops registryapi.NamespaceOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops registryapi.NamespaceOps, v *validate.Validator) {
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

// AdminCreateContainerRegistryNamespace creates a namespace.
func (h *Handler) AdminCreateContainerRegistryNamespace(ctx context.Context, req gen.AdminCreateContainerRegistryNamespaceRequestObject) (gen.AdminCreateContainerRegistryNamespaceResponseObject, error) {
	b := req.Body
	settings, err := settingsOf(errcode.Create, b.Settings)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, registrynamespace.CreateInput{
		RegistryID: entity.NewID[entity.ContainerRegistryKind](b.RegistryId),
		Namespace:  b.Namespace,
		Settings:   settings,
		IsGlobal:   b.IsGlobal,
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateContainerRegistryNamespace201JSONResponse(response(v)), nil
}

// GetContainerRegistryNamespace reads one namespace.
func (h *Handler) GetContainerRegistryNamespace(ctx context.Context, req gen.GetContainerRegistryNamespaceRequestObject) (gen.GetContainerRegistryNamespaceResponseObject, error) {
	v, err := h.ops.Get(ctx, namespaceID(req.ContainerRegistryNamespaceId))
	if err != nil {
		return nil, err
	}
	return gen.GetContainerRegistryNamespace200JSONResponse(response(v)), nil
}

// UpdateContainerRegistryNamespace changes the fields sent.
func (h *Handler) UpdateContainerRegistryNamespace(ctx context.Context, req gen.UpdateContainerRegistryNamespaceRequestObject) (gen.UpdateContainerRegistryNamespaceResponseObject, error) {
	var in registrynamespace.UpdateInput
	if b := req.Body; b.Namespace != nil {
		in.Namespace = patch.Set(*b.Namespace)
	}
	if b := req.Body; b.Settings != nil {
		s, err := settingsOf(errcode.Update, b.Settings)
		if err != nil {
			return nil, err
		}
		in.Settings = patch.Set(s)
	}
	v, err := h.ops.Update(ctx, namespaceID(req.ContainerRegistryNamespaceId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateContainerRegistryNamespace200JSONResponse(response(v)), nil
}

// UpdateContainerRegistryNamespaceIsGlobal changes is_global.
func (h *Handler) UpdateContainerRegistryNamespaceIsGlobal(ctx context.Context, req gen.UpdateContainerRegistryNamespaceIsGlobalRequestObject) (gen.UpdateContainerRegistryNamespaceIsGlobalResponseObject, error) {
	v, err := h.ops.UpdateIsGlobal(ctx, namespaceID(req.ContainerRegistryNamespaceId), registrynamespace.IsGlobalInput{IsGlobal: req.Body.IsGlobal})
	if err != nil {
		return nil, err
	}
	return gen.UpdateContainerRegistryNamespaceIsGlobal200JSONResponse(response(v)), nil
}

// AdminSearchContainerRegistryNamespaces reads one page of namespaces.
func (h *Handler) AdminSearchContainerRegistryNamespaces(ctx context.Context, req gen.AdminSearchContainerRegistryNamespacesRequestObject) (gen.AdminSearchContainerRegistryNamespacesResponseObject, error) {
	var in registrynamespace.SearchInput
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
	out := gen.ContainerRegistryNamespacePage{Items: make([]gen.ContainerRegistryNamespace, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchContainerRegistryNamespaces200JSONResponse(out), nil
}

// The operations below are not implemented and answer 501.

// PartialBulkPurgeContainerRegistryNamespace is not implemented.
func (h *Handler) PartialBulkPurgeContainerRegistryNamespace(context.Context, gen.PartialBulkPurgeContainerRegistryNamespaceRequestObject) (gen.PartialBulkPurgeContainerRegistryNamespaceResponseObject, error) {
	return nil, notImplemented(errcode.Purge)
}

// ScopedSearchContainerRegistryNamespaces is not implemented.
func (h *Handler) ScopedSearchContainerRegistryNamespaces(context.Context, gen.ScopedSearchContainerRegistryNamespacesRequestObject) (gen.ScopedSearchContainerRegistryNamespacesResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

// PurgeContainerRegistryNamespace is not implemented.
func (h *Handler) PurgeContainerRegistryNamespace(context.Context, gen.PurgeContainerRegistryNamespaceRequestObject) (gen.PurgeContainerRegistryNamespaceResponseObject, error) {
	return nil, notImplemented(errcode.Purge)
}

// DeleteContainerRegistryNamespaceQuota is not implemented.
func (h *Handler) DeleteContainerRegistryNamespaceQuota(context.Context, gen.DeleteContainerRegistryNamespaceQuotaRequestObject) (gen.DeleteContainerRegistryNamespaceQuotaResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// GetContainerRegistryNamespaceQuota is not implemented.
func (h *Handler) GetContainerRegistryNamespaceQuota(context.Context, gen.GetContainerRegistryNamespaceQuotaRequestObject) (gen.GetContainerRegistryNamespaceQuotaResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// UpdateContainerRegistryNamespaceQuota is not implemented.
func (h *Handler) UpdateContainerRegistryNamespaceQuota(context.Context, gen.UpdateContainerRegistryNamespaceQuotaRequestObject) (gen.UpdateContainerRegistryNamespaceQuotaResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// ScanContainerRegistryNamespace is not implemented.
func (h *Handler) ScanContainerRegistryNamespace(context.Context, gen.ScanContainerRegistryNamespaceRequestObject) (gen.ScanContainerRegistryNamespaceResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// IssueContainerRegistryNamespaceWebhookSecret is not implemented.
func (h *Handler) IssueContainerRegistryNamespaceWebhookSecret(context.Context, gen.IssueContainerRegistryNamespaceWebhookSecretRequestObject) (gen.IssueContainerRegistryNamespaceWebhookSecretResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// ReceiveContainerRegistryNamespaceHarborWebhook is not implemented.
func (h *Handler) ReceiveContainerRegistryNamespaceHarborWebhook(context.Context, gen.ReceiveContainerRegistryNamespaceHarborWebhookRequestObject) (gen.ReceiveContainerRegistryNamespaceHarborWebhookResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

func notImplemented(op errcode.Operation) error {
	return errcode.NewEntity(registrynamespace.Type(), op, errcode.NotImplemented).WithMsg("the operation is not implemented")
}

func namespaceID(id openapi_types.UUID) entity.ContainerRegistryNamespaceID {
	return entity.NewID[entity.ContainerRegistryNamespaceKind](id)
}

// settingsOf converts the settings of a body. A body with none has `{}`.
func settingsOf(op errcode.Operation, v *gen.JSON) (entityext.Settings, error) {
	if v == nil {
		return entityext.Settings{}, nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return entityext.Settings{}, registryapi.NamespaceInvalidInput(op, "settings is not valid JSON")
	}
	return registryapi.ParseSettings(registrynamespace.Type(), op, raw)
}

func response(v registrynamespace.Namespace) gen.ContainerRegistryNamespace {
	out := gen.ContainerRegistryNamespace{
		Id:               v.ID.UUID(),
		RegistryId:       v.RegistryID.UUID(),
		Namespace:        v.Namespace,
		Settings:         v.Settings.JSON(),
		HasWebhookSecret: v.HasWebhookSecret,
		IsGlobal:         v.IsGlobal,
		State:            gen.ContainerRegistryNamespaceState(v.State),
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
	if v.DesiredState != lifecycle.NoRequest {
		s := gen.ContainerRegistryNamespaceDesiredState(v.DesiredState)
		out.DesiredState = &s
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ContainerRegistryNamespaceOrderBy) ([]query.Order[registrynamespace.OrderField], error) {
	out := make([]query.Order[registrynamespace.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field registrynamespace.OrderField
			dir   *gen.OrderDirection
		}{
			{registrynamespace.OrderCreatedAt, k.CreatedAt}, {registrynamespace.OrderUpdatedAt, k.UpdatedAt},
			{registrynamespace.OrderNamespace, k.Namespace}, {registrynamespace.OrderIsGlobal, k.IsGlobal},
		} {
			if e.dir == nil {
				continue
			}
			d, err := direction(*e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[registrynamespace.OrderField]{Field: e.field, Direction: d})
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
	return query.Asc, registryapi.NamespaceInvalidFilter(fmt.Sprintf("%q is not an order direction", string(dir)))
}
