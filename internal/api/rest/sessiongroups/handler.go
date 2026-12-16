package sessiongroupsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessiongroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessiongroupapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops sessiongroupapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops sessiongroupapi.Ops, v *validate.Validator) {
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

func groupID(id openapi_types.UUID) entity.SessionGroupID {
	return entity.NewID[entity.SessionGroupKind](id)
}

// CreateSessionGroup creates a session group in a project; the caller is the owner.
func (h *Handler) CreateSessionGroup(ctx context.Context, req gen.CreateSessionGroupRequestObject) (gen.CreateSessionGroupResponseObject, error) {
	b := req.Body
	g, err := h.ops.Create(ctx, sessiongroup.CreateInput{
		ProjectID:   entity.NewID[entity.ProjectKind](b.ProjectId),
		Direction:   sessiongroup.Direction(b.PlacementDirection),
		Enforcement: sessiongroup.Enforcement(b.PlacementEnforcement),
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateSessionGroup201JSONResponse(response(g)), nil
}

// GetSessionGroup reads a session group.
func (h *Handler) GetSessionGroup(ctx context.Context, req gen.GetSessionGroupRequestObject) (gen.GetSessionGroupResponseObject, error) {
	g, err := h.ops.Get(ctx, groupID(req.SessionGroupId))
	if err != nil {
		return nil, err
	}
	return gen.GetSessionGroup200JSONResponse(response(g)), nil
}

// UpdateSessionGroup changes the placement of a session group.
func (h *Handler) UpdateSessionGroup(ctx context.Context, req gen.UpdateSessionGroupRequestObject) (gen.UpdateSessionGroupResponseObject, error) {
	in := sessiongroup.UpdateInput{}
	if v := req.Body.PlacementDirection; v != nil {
		d := sessiongroup.Direction(*v)
		in.Direction = &d
	}
	if v := req.Body.PlacementEnforcement; v != nil {
		e := sessiongroup.Enforcement(*v)
		in.Enforcement = &e
	}
	g, err := h.ops.Update(ctx, groupID(req.SessionGroupId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateSessionGroup200JSONResponse(response(g)), nil
}

// PurgeSessionGroup deletes a session group.
func (h *Handler) PurgeSessionGroup(ctx context.Context, req gen.PurgeSessionGroupRequestObject) (gen.PurgeSessionGroupResponseObject, error) {
	g, err := h.ops.Purge(ctx, groupID(req.SessionGroupId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeSessionGroup200JSONResponse(response(g)), nil
}

// PartialBulkPurgeSessionGroup deletes several session groups, each answered for separately.
func (h *Handler) PartialBulkPurgeSessionGroup(ctx context.Context, req gen.PartialBulkPurgeSessionGroupRequestObject) (gen.PartialBulkPurgeSessionGroupResponseObject, error) {
	ids := make([]entity.SessionGroupID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = groupID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeSessionGroup200JSONResponse(payload(res)), nil
}

// AdminSearchSessionGroups reads one page of the session groups of every project.
func (h *Handler) AdminSearchSessionGroups(ctx context.Context, req gen.AdminSearchSessionGroupsRequestObject) (gen.AdminSearchSessionGroupsResponseObject, error) {
	var in sessiongroup.SearchInput
	if b := req.Body; b != nil {
		var err error
		in, err = searchInput(b.Limit, b.Offset, b.OrderBy, func() (sessiongroup.Filter, error) {
			if b.Filter == nil {
				return sessiongroup.Filter{}, nil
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
	return gen.AdminSearchSessionGroups200JSONResponse(page(res)), nil
}

// ScopedSearchSessionGroups reads one page of the session groups of domains, projects and users.
func (h *Handler) ScopedSearchSessionGroups(ctx context.Context, req gen.ScopedSearchSessionGroupsRequestObject) (gen.ScopedSearchSessionGroupsResponseObject, error) {
	b := req.Body
	scopes, err := sessiongroupapi.Scopes(runtimeIDs(sessiongroup.DomainScope, b.Scope.DomainIds), runtimeIDs(sessiongroup.ProjectScope, b.Scope.ProjectIds), runtimeIDs(sessiongroup.UserScope, b.Scope.UserIds))
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, func() (sessiongroup.Filter, error) {
		if b.Filter == nil {
			return sessiongroup.Filter{}, nil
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
	return gen.ScopedSearchSessionGroups200JSONResponse(page(res)), nil
}

// runtimeIDs turns a list of ids of a scope kind into the ids the scopes carry.
func runtimeIDs[K entity.Kind](scope func(entity.ID[K]) sessiongroup.Scope, ids *[]openapi_types.UUID) []entity.RuntimeID {
	if ids == nil {
		return nil
	}
	out := make([]entity.RuntimeID, len(*ids))
	for i, id := range *ids {
		out[i] = scope(entity.NewID[K](id)).Runtime()
	}
	return out
}

func searchInput(limit, offset *int, order *[]gen.SessionGroupOrderBy, filter func() (sessiongroup.Filter, error)) (sessiongroup.SearchInput, error) {
	var in sessiongroup.SearchInput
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

func response(g sessiongroup.SessionGroup) gen.SessionGroup {
	return gen.SessionGroup{
		Id: g.ID.UUID(), ProjectId: g.ProjectID.UUID(), DomainId: g.DomainID.UUID(), OwnerUserId: g.OwnerUserID.UUID(),
		PlacementDirection: gen.SessionGroupPlacementDirection(g.Direction), PlacementEnforcement: gen.SessionGroupPlacementEnforcement(g.Enforcement),
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, DeletedAt: g.DeletedAt,
	}
}

func page(res query.Result[sessiongroup.SessionGroup]) gen.SessionGroupPage {
	out := gen.SessionGroupPage{Items: make([]gen.SessionGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, g := range res.Items {
		out.Items = append(out.Items, response(g))
	}
	return out
}

func payload(res query.Partial[entity.SessionGroupID, sessiongroup.SessionGroup]) gen.PartialBulkSessionGroupPayload {
	out := gen.PartialBulkSessionGroupPayload{
		Successes: make([]gen.SessionGroup, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, g := range res.Successes {
		out.Successes = append(out.Successes, response(g))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.SessionGroupOrderBy) ([]query.Order[sessiongroup.OrderField], error) {
	out := make([]query.Order[sessiongroup.OrderField], 0, len(keys))
	add := func(d *gen.OrderDirection, f sessiongroup.OrderField) error {
		if d == nil {
			return nil
		}
		dir, err := restfilter.Direction(invalid, *d)
		if err != nil {
			return err
		}
		out = append(out, query.Order[sessiongroup.OrderField]{Field: f, Direction: dir})
		return nil
	}
	for _, k := range keys {
		if err := add(k.CreatedAt, sessiongroup.OrderCreatedAt); err != nil {
			return nil, err
		}
		if err := add(k.UpdatedAt, sessiongroup.OrderUpdatedAt); err != nil {
			return nil, err
		}
	}
	return out, nil
}
