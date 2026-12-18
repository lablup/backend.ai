package usertokensrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/usertokens/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/usertokenapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops usertokenapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops usertokenapi.Ops, v *validate.Validator) {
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

// AdminSearchUserTokens reads one page of the tokens of every user.
func (h *Handler) AdminSearchUserTokens(ctx context.Context, req gen.AdminSearchUserTokensRequestObject) (gen.AdminSearchUserTokensResponseObject, error) {
	var in usertoken.SearchInput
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
	return gen.AdminSearchUserTokens200JSONResponse(page(res)), nil
}

// MySearchUserTokens reads one page of the tokens of the caller.
func (h *Handler) MySearchUserTokens(ctx context.Context, req gen.MySearchUserTokensRequestObject) (gen.MySearchUserTokensResponseObject, error) {
	var in usertoken.SearchInput
	if b := req.Body; b != nil {
		var err error
		in.Page, err = pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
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
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchUserTokens200JSONResponse(page(res)), nil
}

// RevokeUserToken ends a token.
func (h *Handler) RevokeUserToken(ctx context.Context, req gen.RevokeUserTokenRequestObject) (gen.RevokeUserTokenResponseObject, error) {
	t, err := h.ops.Revoke(ctx, tokenID(req.UserTokenId))
	if err != nil {
		return nil, err
	}
	return gen.RevokeUserToken200JSONResponse(response(t)), nil
}

func tokenID(id openapi_types.UUID) entity.UserTokenID {
	return entity.NewFieldID[entity.UserTokenKind](id)
}

func response(t usertoken.Token) gen.UserToken {
	return gen.UserToken{
		Id: t.ID.UUID(), UserId: t.UserID.UUID(), Kind: gen.UserTokenKind(t.Kind), Name: t.Name,
		ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, RevokedAt: t.RevokedAt, CreatedAt: t.CreatedAt,
	}
}

func page(res query.Result[usertoken.Token]) gen.UserTokenPage {
	out := gen.UserTokenPage{Items: make([]gen.UserToken, 0, len(res.Items)), TotalCount: res.Total}
	for _, t := range res.Items {
		out.Items = append(out.Items, response(t))
	}
	return out
}

func orders(keys []gen.UserTokenOrderBy) ([]query.Order[usertoken.OrderField], error) {
	out := make([]query.Order[usertoken.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(usertokenapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[usertoken.OrderField]{Field: usertoken.OrderCreatedAt, Direction: d})
	}
	return out, nil
}
