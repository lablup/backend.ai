package ingressaccesstokensrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/ingressaccesstokenapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingressaccesstokens/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops ingressaccesstokenapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops ingressaccesstokenapi.Ops, v *validate.Validator) {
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

// CreateIngressAccessToken makes an access token. The token text is in this answer only.
func (h *Handler) CreateIngressAccessToken(ctx context.Context, req gen.CreateIngressAccessTokenRequestObject) (gen.CreateIngressAccessTokenResponseObject, error) {
	in := ingressfrontend.IssueTokenInput{IngressID: ingressID(req.IngressId)}
	if req.Body != nil {
		in.ExpiresAt = req.Body.ExpiresAt
	}
	res, err := h.ops.IssueToken(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateIngressAccessToken201JSONResponse(gen.CreateIngressAccessTokenPayload{AccessToken: response(res.AccessToken), Token: ingressaccesstokenapi.TokenText(res)}), nil
}

// CreateMyIngressAccessToken makes an access token that records the caller. The token text is in
// this answer only.
func (h *Handler) CreateMyIngressAccessToken(ctx context.Context, req gen.CreateMyIngressAccessTokenRequestObject) (gen.CreateMyIngressAccessTokenResponseObject, error) {
	in := ingressfrontend.IssueTokenInput{IngressID: ingressID(req.IngressId)}
	if req.Body != nil {
		in.ExpiresAt = req.Body.ExpiresAt
	}
	res, err := h.ops.IssueMyToken(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateMyIngressAccessToken201JSONResponse(gen.CreateIngressAccessTokenPayload{AccessToken: response(res.AccessToken), Token: ingressaccesstokenapi.TokenText(res)}), nil
}

// GetIngressAccessToken reads one access token.
func (h *Handler) GetIngressAccessToken(ctx context.Context, req gen.GetIngressAccessTokenRequestObject) (gen.GetIngressAccessTokenResponseObject, error) {
	t, err := h.ops.GetToken(ctx, tokenID(req.IngressAccessTokenId))
	if err != nil {
		return nil, err
	}
	return gen.GetIngressAccessToken200JSONResponse(response(t)), nil
}

// SearchIngressAccessTokens reads one page of the access tokens of an ingress.
func (h *Handler) SearchIngressAccessTokens(ctx context.Context, req gen.SearchIngressAccessTokensRequestObject) (gen.SearchIngressAccessTokensResponseObject, error) {
	var in ingressfrontend.TokenSearchInput
	if req.Body != nil {
		var err error
		if in, err = searchInput(*req.Body); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.SearchTokens(ctx, ingressID(req.IngressId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressAccessTokens200JSONResponse(page(res)), nil
}

// SearchIngressAccessTokensOfProject reads one page of the access tokens of the ingresses of a
// project.
func (h *Handler) SearchIngressAccessTokensOfProject(ctx context.Context, req gen.SearchIngressAccessTokensOfProjectRequestObject) (gen.SearchIngressAccessTokensOfProjectResponseObject, error) {
	var in ingressfrontend.TokenSearchInput
	if req.Body != nil {
		var err error
		if in, err = searchInput(*req.Body); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.SearchTokensOfProject(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressAccessTokensOfProject200JSONResponse(page(res)), nil
}

// PurgeIngressAccessToken removes an access token.
func (h *Handler) PurgeIngressAccessToken(ctx context.Context, req gen.PurgeIngressAccessTokenRequestObject) (gen.PurgeIngressAccessTokenResponseObject, error) {
	t, err := h.ops.PurgeToken(ctx, tokenID(req.IngressAccessTokenId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeIngressAccessToken200JSONResponse(response(t)), nil
}

func ingressID(id uuid.UUID) ingress.IngressID { return entity.NewID[ingress.Kind](id) }

func tokenID(id uuid.UUID) ingressfrontendid.AccessTokenID {
	return entity.NewFieldID[ingressfrontendid.AccessTokenKind](id)
}

func searchInput(b gen.SearchIngressAccessTokensInput) (ingressfrontend.TokenSearchInput, error) {
	var in ingressfrontend.TokenSearchInput
	p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return in, err
		}
	}
	if f := b.Filter; f != nil {
		in.Filter = ingressfrontend.TokenFilter{
			ID:        restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
			ExpiresAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.ExpiresAt)),
			CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
			HasUser:   f.HasUser,
		}
	}
	return in, nil
}

func orders(keys []gen.IngressAccessTokenOrderBy) ([]query.Order[ingressfrontend.TokenOrderField], error) {
	out := make([]query.Order[ingressfrontend.TokenOrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressfrontend.TokenOrderField
			dir   *gen.OrderDirection
		}{{ingressfrontend.TokenOrderCreatedAt, k.CreatedAt}, {ingressfrontend.TokenOrderExpiresAt, k.ExpiresAt}} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(ingressaccesstokenapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[ingressfrontend.TokenOrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

func page(res query.Result[ingressfrontend.AccessToken]) gen.IngressAccessTokenPage {
	out := gen.IngressAccessTokenPage{Items: make([]gen.IngressAccessToken, 0, len(res.Items)), TotalCount: res.Total}
	for _, t := range res.Items {
		out.Items = append(out.Items, response(t))
	}
	return out
}

func response(t ingressfrontend.AccessToken) gen.IngressAccessToken {
	out := gen.IngressAccessToken{Id: t.ID.UUID(), IngressId: t.IngressID.UUID(), ExpiresAt: t.ExpiresAt, CreatedAt: t.CreatedAt}
	if t.UserID != nil {
		id := t.UserID.UUID()
		out.UserId = &id
	}
	return out
}
