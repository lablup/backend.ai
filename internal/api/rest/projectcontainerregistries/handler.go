package projectcontainerregistriesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/projectcontainerregistries/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops registryapi.ProjectOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops registryapi.ProjectOps, v *validate.Validator) {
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

// LinkProjectContainerRegistry relates one project and one namespace.
func (h *Handler) LinkProjectContainerRegistry(ctx context.Context, req gen.LinkProjectContainerRegistryRequestObject) (gen.LinkProjectContainerRegistryResponseObject, error) {
	r, err := h.ops.Link(ctx, linkItem(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkProjectContainerRegistry200JSONResponse(response(r)), nil
}

// UnlinkProjectContainerRegistry unrelates one project and one namespace.
func (h *Handler) UnlinkProjectContainerRegistry(ctx context.Context, req gen.UnlinkProjectContainerRegistryRequestObject) (gen.UnlinkProjectContainerRegistryResponseObject, error) {
	r, err := h.ops.Unlink(ctx, pairItem(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkProjectContainerRegistry200JSONResponse{ProjectId: r.ProjectID.UUID(), NamespaceId: r.NamespaceID.UUID()}, nil
}

// UpdateProjectContainerRegistry changes the default of a relation.
func (h *Handler) UpdateProjectContainerRegistry(ctx context.Context, req gen.UpdateProjectContainerRegistryRequestObject) (gen.UpdateProjectContainerRegistryResponseObject, error) {
	b := req.Body
	r, err := h.ops.UpdateDefault(ctx, registrynamespace.ProjectRelation{ProjectID: projectID(b.ProjectId), NamespaceID: namespaceID(b.NamespaceId), IsDefault: b.IsDefault})
	if err != nil {
		return nil, err
	}
	return gen.UpdateProjectContainerRegistry200JSONResponse(response(r)), nil
}

// PartialBulkLinkProjectContainerRegistry relates each project and namespace pair.
func (h *Handler) PartialBulkLinkProjectContainerRegistry(ctx context.Context, req gen.PartialBulkLinkProjectContainerRegistryRequestObject) (gen.PartialBulkLinkProjectContainerRegistryResponseObject, error) {
	items := make([]registrynamespace.ProjectRelation, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = linkItem(it)
	}
	res, err := h.ops.PartialBulkLink(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkProjectContainerRegistryPayload{
		Successes: make([]gen.ProjectContainerRegistry, 0, len(res.Successes)),
		Failed:    failures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, response(r))
	}
	return gen.PartialBulkLinkProjectContainerRegistry200JSONResponse(out), nil
}

// PartialBulkUnlinkProjectContainerRegistry unrelates each project and namespace pair.
func (h *Handler) PartialBulkUnlinkProjectContainerRegistry(ctx context.Context, req gen.PartialBulkUnlinkProjectContainerRegistryRequestObject) (gen.PartialBulkUnlinkProjectContainerRegistryResponseObject, error) {
	items := make([]registrynamespace.ProjectRelation, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = pairItem(it)
	}
	res, err := h.ops.PartialBulkUnlink(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkProjectContainerRegistryPayload{
		Successes: make([]gen.UnlinkedProjectContainerRegistry, 0, len(res.Successes)),
		Failed:    failures(res.Failed),
	}
	for _, r := range res.Successes {
		out.Successes = append(out.Successes, gen.UnlinkedProjectContainerRegistry{ProjectId: r.ProjectID.UUID(), NamespaceId: r.NamespaceID.UUID()})
	}
	return gen.PartialBulkUnlinkProjectContainerRegistry200JSONResponse(out), nil
}

// AdminSearchProjectContainerRegistries reads one page of the relations of every project.
func (h *Handler) AdminSearchProjectContainerRegistries(ctx context.Context, req gen.AdminSearchProjectContainerRegistriesRequestObject) (gen.AdminSearchProjectContainerRegistriesResponseObject, error) {
	var in registrynamespace.ProjectSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = globalFilter(*b.Filter)
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ProjectContainerRegistryPage{Items: make([]gen.ProjectContainerRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, response(r))
	}
	return gen.AdminSearchProjectContainerRegistries200JSONResponse(out), nil
}

func globalFilter(f gen.AdminProjectContainerRegistryFilter) registrynamespace.ProjectFilter {
	out := registrynamespace.ProjectFilter{
		ProjectID:   restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		NamespaceID: restfilter.UUID((*restfilter.UUIDInput)(f.NamespaceId)),
		IsDefault:   f.IsDefault,
		And:         nested(f.AND), Or: nested(f.OR), Not: nested(f.NOT),
	}
	return out
}

// nested converts the list of a nested filter; a nil list is nil.
func nested(list *[]gen.AdminProjectContainerRegistryFilter) []registrynamespace.ProjectFilter {
	if list == nil {
		return nil
	}
	out := make([]registrynamespace.ProjectFilter, len(*list))
	for i, f := range *list {
		out[i] = globalFilter(f)
	}
	return out
}

func response(r registrynamespace.ProjectRelation) gen.ProjectContainerRegistry {
	return gen.ProjectContainerRegistry{ProjectId: r.ProjectID.UUID(), NamespaceId: r.NamespaceID.UUID(), IsDefault: r.IsDefault}
}

func linkItem(it gen.ProjectContainerRegistryLinkInput) registrynamespace.ProjectRelation {
	return registrynamespace.ProjectRelation{
		ProjectID: projectID(it.ProjectId), NamespaceID: namespaceID(it.NamespaceId), IsDefault: it.IsDefault != nil && *it.IsDefault,
	}
}

func pairItem(it gen.ProjectContainerRegistryPairInput) registrynamespace.ProjectRelation {
	return registrynamespace.ProjectRelation{ProjectID: projectID(it.ProjectId), NamespaceID: namespaceID(it.NamespaceId)}
}

func failures(failed []query.Failure[registrynamespace.ProjectRelation]) []gen.ProjectContainerRegistryFailure {
	out := make([]gen.ProjectContainerRegistryFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, gen.ProjectContainerRegistryFailure{
			ProjectId: f.ID.ProjectID.UUID(), NamespaceId: f.ID.NamespaceID.UUID(), Message: registryapi.FailureMessage(f.Err),
		})
	}
	return out
}

func projectID(id openapi_types.UUID) entity.ProjectID { return entity.NewID[entity.ProjectKind](id) }

func namespaceID(id openapi_types.UUID) entity.ContainerRegistryNamespaceID {
	return entity.NewID[entity.ContainerRegistryNamespaceKind](id)
}
