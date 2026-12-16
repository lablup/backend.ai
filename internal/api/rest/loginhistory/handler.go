package loginhistoryrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/loginhistoryapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/loginhistory/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops loginhistoryapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops loginhistoryapi.Ops, v *validate.Validator) {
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

// AdminSearchLoginHistories reads one page of the history of every user by offset.
func (h *Handler) AdminSearchLoginHistories(ctx context.Context, req gen.AdminSearchLoginHistoriesRequestObject) (gen.AdminSearchLoginHistoriesResponseObject, error) {
	var in loginhistory.SearchInput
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
	return gen.AdminSearchLoginHistories200JSONResponse(page(res)), nil
}

// AdminSearchLoginHistoriesCursor reads one page of the history of every user after a cursor.
func (h *Handler) AdminSearchLoginHistoriesCursor(ctx context.Context, req gen.AdminSearchLoginHistoriesCursorRequestObject) (gen.AdminSearchLoginHistoriesCursorResponseObject, error) {
	var in loginhistory.CursorSearchInput
	if b := req.Body; b != nil {
		in.After, in.Limit = b.After, b.Limit
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	res, err := h.ops.GlobalCursorSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchLoginHistoriesCursor200JSONResponse(connection(res)), nil
}

// ScopedSearchLoginHistories reads one page of the history of the users of the scope.
func (h *Handler) ScopedSearchLoginHistories(ctx context.Context, req gen.ScopedSearchLoginHistoriesRequestObject) (gen.ScopedSearchLoginHistoriesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	users := make([]entity.UserID, len(b.Scope.UserIds))
	for i, id := range b.Scope.UserIds {
		users[i] = entity.NewID[entity.UserKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, loginhistory.ScopedSearchInput{UserIDs: users, SearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchLoginHistories200JSONResponse(page(res)), nil
}

// MySearchLoginHistories reads one page of the history of the caller.
func (h *Handler) MySearchLoginHistories(ctx context.Context, req gen.MySearchLoginHistoriesRequestObject) (gen.MySearchLoginHistoriesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchLoginHistories200JSONResponse(page(res)), nil
}

func searchInput(limit, offset *int, order *[]gen.LoginHistoryOrderBy, filter *gen.ScopedLoginHistoryFilter) (loginhistory.SearchInput, error) {
	var in loginhistory.SearchInput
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

func response(h loginhistory.LoginHistory) gen.LoginHistory {
	out := gen.LoginHistory{
		Id: h.ID.UUID(), UserId: h.UserID.UUID(), Result: gen.LoginAttemptResult(h.Result),
		FailReason: h.FailReason, ClientIp: h.ClientIP, CreatedAt: h.CreatedAt,
	}
	if h.DomainID != nil {
		id := h.DomainID.UUID()
		out.DomainId = &id
	}
	return out
}

func page(res query.Result[loginhistory.LoginHistory]) gen.LoginHistoryPage {
	out := gen.LoginHistoryPage{Items: make([]gen.LoginHistory, 0, len(res.Items)), TotalCount: res.Total}
	for _, h := range res.Items {
		out.Items = append(out.Items, response(h))
	}
	return out
}

func connection(p loginhistory.CursorPage) gen.LoginHistoryConnection {
	out := gen.LoginHistoryConnection{
		Edges:    make([]gen.LoginHistoryEdge, len(p.Items)),
		PageInfo: gen.PageInfo{HasNextPage: p.HasNext},
	}
	for i, it := range p.Items {
		out.Edges[i] = gen.LoginHistoryEdge{Node: response(it.History), Cursor: it.Cursor}
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

func orders(keys []gen.LoginHistoryOrderBy) ([]query.Order[loginhistory.OrderField], error) {
	out := make([]query.Order[loginhistory.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(loginhistoryapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[loginhistory.OrderField]{Field: loginhistory.OrderCreatedAt, Direction: d})
	}
	return out, nil
}
