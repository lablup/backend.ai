package sessiontemplatesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessiontemplates/gen"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops sessiontemplateapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops sessiontemplateapi.Ops, v *validate.Validator) {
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

func templateID(id openapi_types.UUID) entity.SessionTemplateID {
	return entity.NewID[entity.SessionTemplateKind](id)
}

// CreateSessionTemplate creates a session template.
func (h *Handler) CreateSessionTemplate(ctx context.Context, req gen.CreateSessionTemplateRequestObject) (gen.CreateSessionTemplateResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	t, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateSessionTemplate201JSONResponse(response(t)), nil
}

// GetSessionTemplate reads one session template.
func (h *Handler) GetSessionTemplate(ctx context.Context, req gen.GetSessionTemplateRequestObject) (gen.GetSessionTemplateResponseObject, error) {
	t, err := h.ops.Get(ctx, templateID(req.SessionTemplateId))
	if err != nil {
		return nil, err
	}
	return gen.GetSessionTemplate200JSONResponse(response(t)), nil
}

// UpdateSessionTemplate changes the fields sent.
func (h *Handler) UpdateSessionTemplate(ctx context.Context, req gen.UpdateSessionTemplateRequestObject) (gen.UpdateSessionTemplateResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	t, err := h.ops.Update(ctx, templateID(req.SessionTemplateId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateSessionTemplate200JSONResponse(response(t)), nil
}

// DeleteSessionTemplate soft deletes a session template.
func (h *Handler) DeleteSessionTemplate(ctx context.Context, req gen.DeleteSessionTemplateRequestObject) (gen.DeleteSessionTemplateResponseObject, error) {
	t, err := h.ops.SoftDelete(ctx, templateID(req.SessionTemplateId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteSessionTemplate200JSONResponse(response(t)), nil
}

// RestoreSessionTemplate restores a soft deleted session template.
func (h *Handler) RestoreSessionTemplate(ctx context.Context, req gen.RestoreSessionTemplateRequestObject) (gen.RestoreSessionTemplateResponseObject, error) {
	t, err := h.ops.Restore(ctx, templateID(req.SessionTemplateId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreSessionTemplate200JSONResponse(response(t)), nil
}

// PurgeSessionTemplate deletes a soft deleted session template.
func (h *Handler) PurgeSessionTemplate(ctx context.Context, req gen.PurgeSessionTemplateRequestObject) (gen.PurgeSessionTemplateResponseObject, error) {
	t, err := h.ops.Purge(ctx, templateID(req.SessionTemplateId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeSessionTemplate200JSONResponse(response(t)), nil
}

// PartialBulkDeleteSessionTemplate soft deletes each template of the ids.
func (h *Handler) PartialBulkDeleteSessionTemplate(ctx context.Context, req gen.PartialBulkDeleteSessionTemplateRequestObject) (gen.PartialBulkDeleteSessionTemplateResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, templateIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteSessionTemplate200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreSessionTemplate restores each template of the ids.
func (h *Handler) PartialBulkRestoreSessionTemplate(ctx context.Context, req gen.PartialBulkRestoreSessionTemplateRequestObject) (gen.PartialBulkRestoreSessionTemplateResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, templateIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreSessionTemplate200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeSessionTemplate deletes each soft deleted template of the ids.
func (h *Handler) PartialBulkPurgeSessionTemplate(ctx context.Context, req gen.PartialBulkPurgeSessionTemplateRequestObject) (gen.PartialBulkPurgeSessionTemplateResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, templateIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeSessionTemplate200JSONResponse(payload(res)), nil
}

// AdminSearchSessionTemplates reads one page of session templates.
func (h *Handler) AdminSearchSessionTemplates(ctx context.Context, req gen.AdminSearchSessionTemplatesRequestObject) (gen.AdminSearchSessionTemplatesResponseObject, error) {
	var in sessiontemplate.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchSessionTemplates200JSONResponse(page(res)), nil
}

// ScopedSearchSessionTemplates reads one page of the session templates of the scope.
func (h *Handler) ScopedSearchSessionTemplates(ctx context.Context, req gen.ScopedSearchSessionTemplatesRequestObject) (gen.ScopedSearchSessionTemplatesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSessionTemplates200JSONResponse(page(res)), nil
}

// MySearchSessionTemplates reads one page of the session templates of the caller.
func (h *Handler) MySearchSessionTemplates(ctx context.Context, req gen.MySearchSessionTemplatesRequestObject) (gen.MySearchSessionTemplatesResponseObject, error) {
	var in sessiontemplate.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = scopedFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchSessionTemplates200JSONResponse(page(res)), nil
}

func page(res query.Result[sessiontemplate.SessionTemplate]) gen.SessionTemplatePage {
	out := gen.SessionTemplatePage{Items: make([]gen.SessionTemplate, 0, len(res.Items)), TotalCount: res.Total}
	for _, t := range res.Items {
		out.Items = append(out.Items, response(t))
	}
	return out
}

func searchInput(limit, offset *int, orderBy *[]gen.SessionTemplateOrderBy) (sessiontemplate.SearchInput, error) {
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return sessiontemplate.SearchInput{}, err
	}
	in := sessiontemplate.SearchInput{Page: p}
	if orderBy != nil {
		in.Order, err = orders(*orderBy)
	}
	return in, err
}
