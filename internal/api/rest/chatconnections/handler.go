package chatconnectionsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/chatconnectionapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/chatconnections/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops chatconnectionapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops chatconnectionapi.Ops, v *validate.Validator) {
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

// CreateMyChatConnection saves a connection of the caller.
func (h *Handler) CreateMyChatConnection(ctx context.Context, req gen.CreateMyChatConnectionRequestObject) (gen.CreateMyChatConnectionResponseObject, error) {
	c, err := h.ops.Create(ctx, chatconnection.CreateInput{
		Name: req.Body.Name, BaseURL: req.Body.BaseUrl, APIKey: (*chatconnection.APIKey)(req.Body.ApiKey), Model: req.Body.Model,
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateMyChatConnection201JSONResponse(response(c)), nil
}

// GetChatConnection reads one connection.
func (h *Handler) GetChatConnection(ctx context.Context, req gen.GetChatConnectionRequestObject) (gen.GetChatConnectionResponseObject, error) {
	c, err := h.ops.Get(ctx, entity.NewFieldID[entity.ChatConnectionKind](req.ChatConnectionId))
	if err != nil {
		return nil, err
	}
	return gen.GetChatConnection200JSONResponse(response(c)), nil
}

// MySearchChatConnections reads one page of the connections of the caller.
func (h *Handler) MySearchChatConnections(ctx context.Context, req gen.MySearchChatConnectionsRequestObject) (gen.MySearchChatConnectionsResponseObject, error) {
	in, err := searchInput(*req.Body)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchChatConnections200JSONResponse(page(res)), nil
}

func searchInput(b gen.MySearchChatConnectionsInput) (chatconnection.SearchInput, error) {
	var in chatconnection.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
		return in, err
	}
	if b.Filter != nil {
		in.Filter = filter(*b.Filter)
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(c chatconnection.ChatConnection) gen.ChatConnection {
	return gen.ChatConnection{
		Id: c.ID.UUID(), UserId: c.UserID.UUID(), Name: c.Name, BaseUrl: c.BaseURL, HasApiKey: c.HasAPIKey,
		Model: c.Model, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func page(res query.Result[chatconnection.ChatConnection]) gen.ChatConnectionPage {
	out := gen.ChatConnectionPage{Items: make([]gen.ChatConnection, 0, len(res.Items)), TotalCount: res.Total}
	for _, c := range res.Items {
		out.Items = append(out.Items, response(c))
	}
	return out
}

func orders(keys []gen.ChatConnectionOrderBy) ([]query.Order[chatconnection.OrderField], error) {
	out := make([]query.Order[chatconnection.OrderField], 0, len(keys))
	for _, k := range keys {
		var field chatconnection.OrderField
		var dir gen.OrderDirection
		switch {
		case k.Name != nil:
			field, dir = chatconnection.OrderName, *k.Name
		case k.CreatedAt != nil:
			field, dir = chatconnection.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = chatconnection.OrderUpdatedAt, *k.UpdatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(chatconnectionapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[chatconnection.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func filter(f gen.ScopedChatConnectionFilter) chatconnection.Filter {
	return chatconnection.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Name: restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		And:       nested(f.AND), Or: nested(f.OR), Not: nested(f.NOT),
	}
}

// nested converts the list of a nested filter; a nil or empty list is nil.
func nested(list *[]gen.ScopedChatConnectionFilter) []chatconnection.Filter {
	if list == nil || len(*list) == 0 {
		return nil
	}
	out := make([]chatconnection.Filter, len(*list))
	for i, f := range *list {
		out[i] = filter(f)
	}
	return out
}
