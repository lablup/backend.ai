package systemsessionenvironsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/systemsessionenvirons/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/systemsessionenvironapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops systemsessionenvironapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops systemsessionenvironapi.Ops, v *validate.Validator) {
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

func environID(id openapi_types.UUID) entity.SystemSessionEnvironID {
	return entity.NewID[entity.SystemSessionEnvironKind](id)
}

func environIDs(list []openapi_types.UUID) []entity.SystemSessionEnvironID {
	out := make([]entity.SystemSessionEnvironID, len(list))
	for i, id := range list {
		out[i] = environID(id)
	}
	return out
}

// CreateSystemSessionEnviron creates an environ in a domain or a project.
func (h *Handler) CreateSystemSessionEnviron(ctx context.Context, req gen.CreateSystemSessionEnvironRequestObject) (gen.CreateSystemSessionEnvironResponseObject, error) {
	b := req.Body
	v, err := h.ops.Create(ctx, systemsessionenviron.CreateInput{
		ScopeType: systemsessionenviron.ScopeType(b.ScopeType), ScopeID: b.ScopeId,
		Key: b.Key, ValueSource: systemsessionenviron.ValueSource(b.ValueSource),
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateSystemSessionEnviron201JSONResponse(response(v)), nil
}

// AdminCreateSystemSessionEnviron creates a public environ.
func (h *Handler) AdminCreateSystemSessionEnviron(ctx context.Context, req gen.AdminCreateSystemSessionEnvironRequestObject) (gen.AdminCreateSystemSessionEnvironResponseObject, error) {
	b := req.Body
	v, err := h.ops.PublicCreate(ctx, systemsessionenviron.PublicInput{Key: b.Key, ValueSource: systemsessionenviron.ValueSource(b.ValueSource)})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateSystemSessionEnviron201JSONResponse(response(v)), nil
}

// GetSystemSessionEnviron reads an environ, a deleted one too.
func (h *Handler) GetSystemSessionEnviron(ctx context.Context, req gen.GetSystemSessionEnvironRequestObject) (gen.GetSystemSessionEnvironResponseObject, error) {
	v, err := h.ops.Get(ctx, environID(req.SystemSessionEnvironId))
	if err != nil {
		return nil, err
	}
	return gen.GetSystemSessionEnviron200JSONResponse(response(v)), nil
}

// UpdateSystemSessionEnviron changes the key of an environ.
func (h *Handler) UpdateSystemSessionEnviron(ctx context.Context, req gen.UpdateSystemSessionEnvironRequestObject) (gen.UpdateSystemSessionEnvironResponseObject, error) {
	v, err := h.ops.Update(ctx, environID(req.SystemSessionEnvironId), systemsessionenviron.UpdateInput{Key: req.Body.Key})
	if err != nil {
		return nil, err
	}
	return gen.UpdateSystemSessionEnviron200JSONResponse(response(v)), nil
}

// DeleteSystemSessionEnviron soft deletes an environ.
func (h *Handler) DeleteSystemSessionEnviron(ctx context.Context, req gen.DeleteSystemSessionEnvironRequestObject) (gen.DeleteSystemSessionEnvironResponseObject, error) {
	v, err := h.ops.SoftDelete(ctx, environID(req.SystemSessionEnvironId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteSystemSessionEnviron200JSONResponse(response(v)), nil
}

// RestoreSystemSessionEnviron restores a deleted environ.
func (h *Handler) RestoreSystemSessionEnviron(ctx context.Context, req gen.RestoreSystemSessionEnvironRequestObject) (gen.RestoreSystemSessionEnvironResponseObject, error) {
	v, err := h.ops.Restore(ctx, environID(req.SystemSessionEnvironId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreSystemSessionEnviron200JSONResponse(response(v)), nil
}

// PurgeSystemSessionEnviron deletes an environ for good.
func (h *Handler) PurgeSystemSessionEnviron(ctx context.Context, req gen.PurgeSystemSessionEnvironRequestObject) (gen.PurgeSystemSessionEnvironResponseObject, error) {
	v, err := h.ops.Purge(ctx, environID(req.SystemSessionEnvironId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeSystemSessionEnviron200JSONResponse(response(v)), nil
}

// PartialBulkDeleteSystemSessionEnviron soft deletes several environs, each answered for separately.
func (h *Handler) PartialBulkDeleteSystemSessionEnviron(ctx context.Context, req gen.PartialBulkDeleteSystemSessionEnvironRequestObject) (gen.PartialBulkDeleteSystemSessionEnvironResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, environIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteSystemSessionEnviron200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreSystemSessionEnviron restores several environs, each answered for separately.
func (h *Handler) PartialBulkRestoreSystemSessionEnviron(ctx context.Context, req gen.PartialBulkRestoreSystemSessionEnvironRequestObject) (gen.PartialBulkRestoreSystemSessionEnvironResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, environIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreSystemSessionEnviron200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeSystemSessionEnviron purges several environs, each answered for separately.
func (h *Handler) PartialBulkPurgeSystemSessionEnviron(ctx context.Context, req gen.PartialBulkPurgeSystemSessionEnvironRequestObject) (gen.PartialBulkPurgeSystemSessionEnvironResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, environIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeSystemSessionEnviron200JSONResponse(payload(res)), nil
}

// AdminSearchSystemSessionEnvirons reads one page of the environs of every scope.
func (h *Handler) AdminSearchSystemSessionEnvirons(ctx context.Context, req gen.AdminSearchSystemSessionEnvironsRequestObject) (gen.AdminSearchSystemSessionEnvironsResponseObject, error) {
	var in systemsessionenviron.SearchInput
	if b := req.Body; b != nil {
		var err error
		in, err = searchInput(b.Limit, b.Offset, b.OrderBy, func() (systemsessionenviron.Filter, error) {
			if b.Filter == nil {
				return systemsessionenviron.Filter{}, nil
			}
			return adminFilter(*b.Filter)
		})
		if err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchSystemSessionEnvirons200JSONResponse(page(res)), nil
}

// ScopedSearchSystemSessionEnvirons reads one page of the environs of domains and projects.
func (h *Handler) ScopedSearchSystemSessionEnvirons(ctx context.Context, req gen.ScopedSearchSystemSessionEnvironsRequestObject) (gen.ScopedSearchSystemSessionEnvironsResponseObject, error) {
	b := req.Body
	var domains []entity.DomainID
	if b.Scope.DomainIds != nil {
		for _, id := range *b.Scope.DomainIds {
			domains = append(domains, entity.NewID[entity.DomainKind](id))
		}
	}
	var projects []entity.ProjectID
	if b.Scope.ProjectIds != nil {
		for _, id := range *b.Scope.ProjectIds {
			projects = append(projects, entity.NewID[entity.ProjectKind](id))
		}
	}
	scopes, err := systemsessionenvironapi.Scopes(domains, projects)
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, func() (systemsessionenviron.Filter, error) {
		if b.Filter == nil {
			return systemsessionenviron.Filter{}, nil
		}
		return scopedFilter(*b.Filter)
	})
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSystemSessionEnvirons200JSONResponse(page(res)), nil
}

// PublicSearchSystemSessionEnvirons reads one page of the public environs.
func (h *Handler) PublicSearchSystemSessionEnvirons(ctx context.Context, req gen.PublicSearchSystemSessionEnvironsRequestObject) (gen.PublicSearchSystemSessionEnvironsResponseObject, error) {
	var in systemsessionenviron.SearchInput
	if b := req.Body; b != nil {
		var err error
		in, err = searchInput(b.Limit, b.Offset, b.OrderBy, func() (systemsessionenviron.Filter, error) {
			if b.Filter == nil {
				return systemsessionenviron.Filter{}, nil
			}
			return publicFilter(*b.Filter)
		})
		if err != nil {
			return nil, err
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchSystemSessionEnvirons200JSONResponse(page(res)), nil
}

// ListSystemSessionEnvironValueSources lists the value sources. Any signed in account may read it.
func (h *Handler) ListSystemSessionEnvironValueSources(context.Context, gen.ListSystemSessionEnvironValueSourcesRequestObject) (gen.ListSystemSessionEnvironValueSourcesResponseObject, error) {
	sources := systemsessionenviron.ValueSources()
	out := gen.SystemSessionEnvironValueSourceList{Items: make([]string, len(sources))}
	for i, s := range sources {
		out.Items[i] = string(s)
	}
	return gen.ListSystemSessionEnvironValueSources200JSONResponse(out), nil
}

func searchInput(limit, offset *int, order *[]gen.SystemSessionEnvironOrderBy, filter func() (systemsessionenviron.Filter, error)) (systemsessionenviron.SearchInput, error) {
	var in systemsessionenviron.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if in.Filter, err = filter(); err != nil {
		return in, err
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(v systemsessionenviron.SystemSessionEnviron) gen.SystemSessionEnviron {
	return gen.SystemSessionEnviron{
		Id: v.ID.UUID(), Key: v.Key, ValueSource: string(v.ValueSource), ScopeType: gen.SystemSessionEnvironScopeType(v.ScopeType),
		ScopeId: v.ScopeID, State: gen.SystemSessionEnvironState(v.State), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, DeletedAt: v.DeletedAt,
	}
}

func page(res query.Result[systemsessionenviron.SystemSessionEnviron]) gen.SystemSessionEnvironPage {
	out := gen.SystemSessionEnvironPage{Items: make([]gen.SystemSessionEnviron, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.SystemSessionEnvironID, systemsessionenviron.SystemSessionEnviron]) gen.PartialBulkSystemSessionEnvironPayload {
	out := gen.PartialBulkSystemSessionEnvironPayload{
		Successes: make([]gen.SystemSessionEnviron, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.SystemSessionEnvironOrderBy) ([]query.Order[systemsessionenviron.OrderField], error) {
	out := make([]query.Order[systemsessionenviron.OrderField], 0, len(keys))
	add := func(d *gen.OrderDirection, f systemsessionenviron.OrderField) error {
		if d == nil {
			return nil
		}
		dir, err := restfilter.Direction(invalid, *d)
		if err != nil {
			return err
		}
		out = append(out, query.Order[systemsessionenviron.OrderField]{Field: f, Direction: dir})
		return nil
	}
	for _, k := range keys {
		for _, a := range []struct {
			d *gen.OrderDirection
			f systemsessionenviron.OrderField
		}{{k.Key, systemsessionenviron.OrderKey}, {k.ValueSource, systemsessionenviron.OrderValueSource}, {k.CreatedAt, systemsessionenviron.OrderCreatedAt}, {k.UpdatedAt, systemsessionenviron.OrderUpdatedAt}} {
			if err := add(a.d, a.f); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
