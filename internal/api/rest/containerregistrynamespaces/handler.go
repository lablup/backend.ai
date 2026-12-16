package containerregistrynamespacesrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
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
	ops   registryapi.NamespaceOps
	quota registryapi.QuotaOps
	scans registryapi.ScanOps
}

// Ops are the operations the routes of the tag call: the namespace, its quota and its scans.
type Ops struct {
	Namespaces registryapi.NamespaceOps
	Quota      registryapi.QuotaOps
	Scans      registryapi.ScanOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops.Namespaces, quota: ops.Quota, scans: ops.Scans}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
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

// PartialBulkPurgeContainerRegistryNamespace requests the permanent deletion of each namespace of the ids.
func (h *Handler) PartialBulkPurgeContainerRegistryNamespace(ctx context.Context, req gen.PartialBulkPurgeContainerRegistryNamespaceRequestObject) (gen.PartialBulkPurgeContainerRegistryNamespaceResponseObject, error) {
	ids := make([]entity.ContainerRegistryNamespaceID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = namespaceID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkContainerRegistryNamespacePayload{
		Successes: make([]gen.ContainerRegistryNamespace, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: registryapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeContainerRegistryNamespace202JSONResponse(out), nil
}

// ScopedSearchContainerRegistryNamespaces reads one page of the namespaces the scope reaches.
func (h *Handler) ScopedSearchContainerRegistryNamespaces(ctx context.Context, req gen.ScopedSearchContainerRegistryNamespacesRequestObject) (gen.ScopedSearchContainerRegistryNamespacesResponseObject, error) {
	b := req.Body
	scopes := scopesOf(b.Scope)
	if len(scopes) == 0 {
		return nil, registryapi.NamespaceInvalidInput(errcode.Search, "the scope names no domain and no project")
	}
	var in registrynamespace.SearchInput
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in.Page = page
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	out := gen.ContainerRegistryNamespacePage{Items: make([]gen.ContainerRegistryNamespace, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.ScopedSearchContainerRegistryNamespaces200JSONResponse(out), nil
}

// scopesOf converts the scope of a body: the domains first, then the projects.
func scopesOf(s *gen.ContainerRegistryNamespaceScope) []registrynamespace.Scope {
	if s == nil {
		return nil
	}
	var out []registrynamespace.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, registrynamespace.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, registrynamespace.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	return out
}

// PurgeContainerRegistryNamespace requests the permanent deletion of a namespace and its images.
func (h *Handler) PurgeContainerRegistryNamespace(ctx context.Context, req gen.PurgeContainerRegistryNamespaceRequestObject) (gen.PurgeContainerRegistryNamespaceResponseObject, error) {
	v, err := h.ops.Purge(ctx, namespaceID(req.ContainerRegistryNamespaceId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeContainerRegistryNamespace202JSONResponse(response(v)), nil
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
			d, err := restfilter.Direction(registryapi.NamespaceInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[registrynamespace.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

// GetContainerRegistryNamespaceQuota reads the quota of a namespace from the registry.
func (h *Handler) GetContainerRegistryNamespaceQuota(ctx context.Context, req gen.GetContainerRegistryNamespaceQuotaRequestObject) (gen.GetContainerRegistryNamespaceQuotaResponseObject, error) {
	q, err := h.quota.GetQuota(ctx, namespaceID(req.ContainerRegistryNamespaceId))
	if err != nil {
		return nil, err
	}
	return gen.GetContainerRegistryNamespaceQuota200JSONResponse{LimitBytes: q.LimitBytes}, nil
}

// UpdateContainerRegistryNamespaceQuota sets the quota of a namespace in the registry.
func (h *Handler) UpdateContainerRegistryNamespaceQuota(ctx context.Context, req gen.UpdateContainerRegistryNamespaceQuotaRequestObject) (gen.UpdateContainerRegistryNamespaceQuotaResponseObject, error) {
	q, err := h.quota.SetQuota(ctx, namespaceID(req.ContainerRegistryNamespaceId), req.Body.LimitBytes)
	if err != nil {
		return nil, err
	}
	return gen.UpdateContainerRegistryNamespaceQuota200JSONResponse{LimitBytes: q.LimitBytes}, nil
}

// DeleteContainerRegistryNamespaceQuota removes the quota of a namespace in the registry.
func (h *Handler) DeleteContainerRegistryNamespaceQuota(ctx context.Context, req gen.DeleteContainerRegistryNamespaceQuotaRequestObject) (gen.DeleteContainerRegistryNamespaceQuotaResponseObject, error) {
	q, err := h.quota.DeleteQuota(ctx, namespaceID(req.ContainerRegistryNamespaceId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteContainerRegistryNamespaceQuota200JSONResponse{LimitBytes: q.LimitBytes}, nil
}

// ScanContainerRegistryNamespace asks for a scan and answers the scan row.
func (h *Handler) ScanContainerRegistryNamespace(ctx context.Context, req gen.ScanContainerRegistryNamespaceRequestObject) (gen.ScanContainerRegistryNamespaceResponseObject, error) {
	var in registrynamespace.ScanInput
	if req.Body != nil {
		in.Reference = req.Body.Reference
	}
	v, err := h.scans.Request(ctx, namespaceID(req.ContainerRegistryNamespaceId), in)
	if err != nil {
		return nil, err
	}
	return gen.ScanContainerRegistryNamespace202JSONResponse(scanResponse(v)), nil
}

// IssueContainerRegistryNamespaceWebhookSecret makes a webhook secret and answers it once.
func (h *Handler) IssueContainerRegistryNamespaceWebhookSecret(ctx context.Context, req gen.IssueContainerRegistryNamespaceWebhookSecretRequestObject) (gen.IssueContainerRegistryNamespaceWebhookSecretResponseObject, error) {
	issued, err := h.ops.IssueWebhookSecret(ctx, namespaceID(req.ContainerRegistryNamespaceId))
	if err != nil {
		return nil, err
	}
	ns := response(issued.Namespace)
	return gen.IssueContainerRegistryNamespaceWebhookSecret200JSONResponse{
		NamespaceId: issued.Namespace.ID.UUID(), Secret: issued.Secret, Namespace: &ns,
	}, nil
}

// ReceiveContainerRegistryNamespaceHarborWebhook handles a Harbor webhook. The Authorization
// header is the webhook secret.
func (h *Handler) ReceiveContainerRegistryNamespaceHarborWebhook(ctx context.Context, req gen.ReceiveContainerRegistryNamespaceHarborWebhookRequestObject) (gen.ReceiveContainerRegistryNamespaceHarborWebhookResponseObject, error) {
	in := registrynamespace.WebhookInput{NamespaceID: namespaceID(req.ContainerRegistryNamespaceId)}
	if req.Params.Authorization != nil {
		in.Secret = *req.Params.Authorization
	}
	if b := req.Body; b != nil {
		in.Event = webhookEvent(*b)
	}
	if err := h.scans.Receive(ctx, in); err != nil {
		return nil, err
	}
	return gen.ReceiveContainerRegistryNamespaceHarborWebhook204Response{}, nil
}

func webhookEvent(b gen.HarborWebhookEvent) registrynamespace.WebhookEvent {
	out := registrynamespace.WebhookEvent{Type: b.Type}
	d := b.EventData
	if d == nil {
		return out
	}
	if r := d.Repository; r != nil {
		if r.Namespace != nil {
			out.Namespace = *r.Namespace
		}
		if r.Name != nil {
			out.Repository = *r.Name
		}
	}
	if d.Resources != nil {
		for _, res := range *d.Resources {
			if res.Tag != nil {
				out.Tags = append(out.Tags, *res.Tag)
			}
		}
	}
	return out
}

func scanResponse(v registrynamespace.Scan) gen.ContainerRegistryNamespaceScan {
	out := gen.ContainerRegistryNamespaceScan{
		Id:           v.ID.UUID(),
		NamespaceId:  v.NamespaceID.UUID(),
		Reference:    v.Reference,
		ScannedCount: v.ScannedCount,
		SkippedCount: v.SkippedCount,
		FailedCount:  v.FailedCount,
		State:        gen.ContainerRegistryNamespaceScanState(v.State),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if v.DesiredState != registrynamespace.ScanNoRequest {
		d := gen.ContainerRegistryNamespaceScanDesiredState(v.DesiredState)
		out.DesiredState = &d
	}
	return out
}
