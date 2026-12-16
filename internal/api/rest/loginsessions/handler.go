package loginsessionsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/loginsessionapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/loginsessions/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops      loginsessionapi.Ops
	users    Users
	renderer Renderer
}

// Users clears the failed login records of a user.
type Users interface {
	UnblockLogin(ctx context.Context, id entity.UserID) (user.User, error)
}

// Renderer renders a user as the JSON of the User schema.
type Renderer interface {
	UserJSON(ctx context.Context, u user.User) ([]byte, error)
}

// Stores are what the routes of the tag call: the Ops of the login sessions, the user store
// that unblocks a login, and the renderer of the user it answers with.
type Stores struct {
	Ops      loginsessionapi.Ops
	Users    Users
	Renderer Renderer
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, stores Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Ops, users: stores.Users, renderer: stores.Renderer}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchLoginSessions reads one page of the sessions of every user.
func (h *Handler) AdminSearchLoginSessions(ctx context.Context, req gen.AdminSearchLoginSessionsRequestObject) (gen.AdminSearchLoginSessionsResponseObject, error) {
	var in loginsession.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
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
	return gen.AdminSearchLoginSessions200JSONResponse(page(res)), nil
}

// ScopedSearchLoginSessions reads one page of the sessions of the users of the scope.
func (h *Handler) ScopedSearchLoginSessions(ctx context.Context, req gen.ScopedSearchLoginSessionsRequestObject) (gen.ScopedSearchLoginSessionsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	users := make([]entity.UserID, len(b.Scope.UserIds))
	for i, id := range b.Scope.UserIds {
		users[i] = entity.NewID[entity.UserKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, loginsession.ScopedSearchInput{UserIDs: users, SearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchLoginSessions200JSONResponse(page(res)), nil
}

// MySearchLoginSessions reads one page of the sessions of the caller.
func (h *Handler) MySearchLoginSessions(ctx context.Context, req gen.MySearchLoginSessionsRequestObject) (gen.MySearchLoginSessionsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchLoginSessions200JSONResponse(page(res)), nil
}

// RevokeLoginSession ends a session.
func (h *Handler) RevokeLoginSession(ctx context.Context, req gen.RevokeLoginSessionRequestObject) (gen.RevokeLoginSessionResponseObject, error) {
	s, err := h.ops.Revoke(ctx, sessionID(req.LoginSessionId))
	if err != nil {
		return nil, err
	}
	return gen.RevokeLoginSession200JSONResponse(response(s)), nil
}

// PartialBulkRevokeLoginSession ends each session of the ids.
func (h *Handler) PartialBulkRevokeLoginSession(ctx context.Context, req gen.PartialBulkRevokeLoginSessionRequestObject) (gen.PartialBulkRevokeLoginSessionResponseObject, error) {
	ids := make([]entity.LoginSessionID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = sessionID(id)
	}
	res, err := h.ops.PartialBulkRevoke(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLoginSessionPayload{
		Successes: make([]gen.LoginSession, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, s := range res.Successes {
		out.Successes = append(out.Successes, response(s))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: loginsessionapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkRevokeLoginSession200JSONResponse(out), nil
}

// RevokeUserLoginSessions ends every active session of a user.
func (h *Handler) RevokeUserLoginSessions(ctx context.Context, req gen.RevokeUserLoginSessionsRequestObject) (gen.RevokeUserLoginSessionsResponseObject, error) {
	res, err := h.ops.RevokeUser(ctx, entity.NewID[entity.UserKind](req.UserId))
	if err != nil {
		return nil, err
	}
	out := gen.RevokedLoginSessionsPayload{RevokedSessions: make([]gen.LoginSession, 0, len(res))}
	for _, s := range res {
		out.RevokedSessions = append(out.RevokedSessions, response(s))
	}
	return gen.RevokeUserLoginSessions200JSONResponse(out), nil
}

// UnblockUserLogin clears the failed login records of a user and answers the user.
func (h *Handler) UnblockUserLogin(ctx context.Context, req gen.UnblockUserLoginRequestObject) (gen.UnblockUserLoginResponseObject, error) {
	u, err := h.users.UnblockLogin(ctx, entity.NewID[entity.UserKind](req.UserId))
	if err != nil {
		return nil, err
	}
	raw, err := h.renderer.UserJSON(ctx, u)
	if err != nil {
		return nil, err
	}
	return rawUserResponse(raw), nil
}

func sessionID(id openapi_types.UUID) entity.LoginSessionID {
	return entity.NewFieldID[entity.LoginSessionKind](id)
}

func searchInput(limit, offset *int, order *[]gen.LoginSessionOrderBy, filter *gen.ScopedLoginSessionFilter) (loginsession.SearchInput, error) {
	var in loginsession.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if filter != nil {
		if in.Filter, err = scopedFilter(*filter); err != nil {
			return in, err
		}
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(s loginsession.LoginSession) gen.LoginSession {
	out := gen.LoginSession{
		Id: s.ID.UUID(), UserId: s.UserID.UUID(), Status: gen.LoginSessionStatus(s.Status),
		LastAccessedAt: s.LastAccessedAt, InvalidatedAt: s.InvalidatedAt, CreatedAt: s.CreatedAt,
	}
	if s.LoginClientTypeID != nil {
		id := s.LoginClientTypeID.UUID()
		out.LoginClientTypeId = &id
	}
	return out
}

func page(res query.Result[loginsession.LoginSession]) gen.LoginSessionPage {
	out := gen.LoginSessionPage{Items: make([]gen.LoginSession, 0, len(res.Items)), TotalCount: res.Total}
	for _, s := range res.Items {
		out.Items = append(out.Items, response(s))
	}
	return out
}

func orders(keys []gen.LoginSessionOrderBy) ([]query.Order[loginsession.OrderField], error) {
	out := make([]query.Order[loginsession.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(loginsessionapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[loginsession.OrderField]{Field: loginsession.OrderCreatedAt, Direction: d})
	}
	return out, nil
}

// rawUserResponse answers 200 with the JSON of the User schema the renderer made, with the same
// headers as the generated 200 response.
type rawUserResponse []byte

func (r rawUserResponse) VisitUnblockUserLoginResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r)
	return err
}
