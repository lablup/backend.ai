package sessionsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops sessionapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops sessionapi.Ops, v *validate.Validator) {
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

func sessionID(id openapi_types.UUID) entity.SessionID { return entity.NewID[entity.SessionKind](id) }

// unsupported is the error of an operation the API does not answer yet.
func unsupported(op errcode.Operation, what string) error { return session.NotSupported(op, what) }

// CreateSession creates a session.
func (h *Handler) CreateSession(ctx context.Context, req gen.CreateSessionRequestObject) (gen.CreateSessionResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	s, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.CreateSession201JSONResponse(out), nil
}

// GetSession reads one session.
func (h *Handler) GetSession(ctx context.Context, req gen.GetSessionRequestObject) (gen.GetSessionResponseObject, error) {
	s, err := h.ops.Get(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.GetSession200JSONResponse(out), nil
}

// UpdateSession changes the name, the tag and the tier.
func (h *Handler) UpdateSession(ctx context.Context, req gen.UpdateSessionRequestObject) (gen.UpdateSessionResponseObject, error) {
	s, err := h.ops.Update(ctx, sessionID(req.SessionId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.UpdateSession200JSONResponse(out), nil
}

// TerminateSession requests the end of a session.
func (h *Handler) TerminateSession(ctx context.Context, req gen.TerminateSessionRequestObject) (gen.TerminateSessionResponseObject, error) {
	force := req.Body != nil && req.Body.Force != nil && *req.Body.Force
	s, err := h.ops.Terminate(ctx, session.TerminateRequest{ID: sessionID(req.SessionId), Force: force})
	if err != nil {
		return nil, err
	}
	out, err := h.response(ctx, s)
	if err != nil {
		return nil, err
	}
	return gen.TerminateSession202JSONResponse(out), nil
}

// PartialBulkTerminateSession requests the end of each session of the body.
func (h *Handler) PartialBulkTerminateSession(ctx context.Context, req gen.PartialBulkTerminateSessionRequestObject) (gen.PartialBulkTerminateSessionResponseObject, error) {
	force := req.Body.Force != nil && *req.Body.Force
	items := make([]session.TerminateRequest, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		items[i] = session.TerminateRequest{ID: sessionID(id), Force: force}
	}
	res, err := h.ops.PartialBulkTerminate(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkSessionPayload{Successes: make([]gen.Session, 0, len(res.Successes)), Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, s := range res.Successes {
		r, err := h.response(ctx, s)
		if err != nil {
			return nil, err
		}
		out.Successes = append(out.Successes, r)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: failureMessage(f.Err)})
	}
	return gen.PartialBulkTerminateSession202JSONResponse(out), nil
}

// AdminSearchSessions reads one page of sessions.
func (h *Handler) AdminSearchSessions(ctx context.Context, req gen.AdminSearchSessionsRequestObject) (gen.AdminSearchSessionsResponseObject, error) {
	var in session.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	page, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchSessions200JSONResponse(page), nil
}

// ScopedSearchSessions reads one page of the sessions of the projects and users of the scope.
func (h *Handler) ScopedSearchSessions(ctx context.Context, req gen.ScopedSearchSessionsRequestObject) (gen.ScopedSearchSessionsResponseObject, error) {
	b := req.Body
	scopes, err := scopes(b.Scope)
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	page, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSessions200JSONResponse(page), nil
}

// MySearchSessions reads one page of the sessions of the caller.
func (h *Handler) MySearchSessions(ctx context.Context, req gen.MySearchSessionsRequestObject) (gen.MySearchSessionsResponseObject, error) {
	var in session.SearchInput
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
	page, err := h.page(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.MySearchSessions200JSONResponse(page), nil
}

// SearchKernelGroupsOfSession reads one page of the kernel groups of a session.
func (h *Handler) SearchKernelGroupsOfSession(ctx context.Context, req gen.SearchKernelGroupsOfSessionRequestObject) (gen.SearchKernelGroupsOfSessionResponseObject, error) {
	q, err := kernelGroupQuery(req.Body)
	if err != nil {
		return nil, err
	}
	groups, err := h.ops.KernelGroups(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	res := session.SelectKernelGroups(groups, q)
	out := gen.KernelGroupPage{Items: make([]gen.KernelGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, g := range res.Items {
		out.Items = append(out.Items, kernelGroupResponse(g))
	}
	return gen.SearchKernelGroupsOfSession200JSONResponse(out), nil
}

// SearchKernelsOfSession reads one page of the kernels of a session.
func (h *Handler) SearchKernelsOfSession(ctx context.Context, req gen.SearchKernelsOfSessionRequestObject) (gen.SearchKernelsOfSessionResponseObject, error) {
	q, err := kernelQuery(req.Body)
	if err != nil {
		return nil, err
	}
	kernels, err := h.ops.CurrentKernels(ctx, sessionID(req.SessionId))
	if err != nil {
		return nil, err
	}
	res := session.SelectKernels(kernels, q)
	out := gen.KernelPage{Items: make([]gen.Kernel, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, kernelResponse(k))
	}
	return gen.SearchKernelsOfSession200JSONResponse(out), nil
}

// AdminAggregateSessions is not supported yet.
func (h *Handler) AdminAggregateSessions(context.Context, gen.AdminAggregateSessionsRequestObject) (gen.AdminAggregateSessionsResponseObject, error) {
	return nil, unsupported(errcode.Search, "the session aggregate")
}

// ScopedAggregateSessions is not supported yet.
func (h *Handler) ScopedAggregateSessions(context.Context, gen.ScopedAggregateSessionsRequestObject) (gen.ScopedAggregateSessionsResponseObject, error) {
	return nil, unsupported(errcode.Search, "the session aggregate")
}

// ComputeSchedule is not supported yet.
func (h *Handler) ComputeSchedule(context.Context, gen.ComputeScheduleRequestObject) (gen.ComputeScheduleResponseObject, error) {
	return nil, unsupported(errcode.Read, "the compute schedule")
}

// PartialBulkCreateSession is not supported yet.
func (h *Handler) PartialBulkCreateSession(context.Context, gen.PartialBulkCreateSessionRequestObject) (gen.PartialBulkCreateSessionResponseObject, error) {
	return nil, unsupported(errcode.Create, "the partial bulk create")
}

// SearchSessionIdleChecksOfSession is not supported yet.
func (h *Handler) SearchSessionIdleChecksOfSession(context.Context, gen.SearchSessionIdleChecksOfSessionRequestObject) (gen.SearchSessionIdleChecksOfSessionResponseObject, error) {
	return nil, unsupported(errcode.Search, "the idle checks")
}

// StartSession is not supported yet.
func (h *Handler) StartSession(context.Context, gen.StartSessionRequestObject) (gen.StartSessionResponseObject, error) {
	return nil, unsupported(errcode.Update, "start")
}

// StopSession is not supported yet.
func (h *Handler) StopSession(context.Context, gen.StopSessionRequestObject) (gen.StopSessionResponseObject, error) {
	return nil, unsupported(errcode.Update, "stop")
}

func (h *Handler) page(ctx context.Context, res query.Result[session.Session]) (gen.SessionPage, error) {
	out := gen.SessionPage{Items: make([]gen.Session, 0, len(res.Items)), TotalCount: res.Total}
	for _, s := range res.Items {
		r, err := h.response(ctx, s)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}

func searchInput(limit, offset *int, orderBy *[]gen.SessionOrderBy) (session.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return session.SearchInput{}, err
	}
	in := session.SearchInput{Page: page}
	if orderBy != nil {
		if in.Order, err = orders(*orderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}
