package rest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/frametest"
	"github.com/lablup/backend.ai/internal/api/frametest/rest/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Handler implements the generated strict server interface of the frame tag.
type Handler struct {
	ops frametest.Ops
}

// Mount registers the routes of the frame tag on mux below baseURL. The strict server
// checks the request body with v before a handler runs. It is the line a moved tag adds
// to the routes of the manager app.
func Mount(mux *http.ServeMux, baseURL string, ops frametest.Ops, v *validate.Validator) {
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

// CreateFrame adds a frame. The name type is made with its Parse function, as the
// conversion code of an entity does.
func (h *Handler) CreateFrame(ctx context.Context, req gen.CreateFrameRequestObject) (gen.CreateFrameResponseObject, error) {
	name, err := entity.ParseDomainName(req.Body.Name)
	if err != nil {
		return nil, errcode.NewEntity(frametest.FrameKind{}.Type(), errcode.Create, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err)
	}
	f, err := h.ops.Create(ctx, frametest.CreateInput{Name: name})
	if err != nil {
		return nil, err
	}
	return gen.CreateFrame201JSONResponse{Id: f.ID.UUID(), Name: f.Name}, nil
}

// GetFrame returns one frame.
func (h *Handler) GetFrame(ctx context.Context, req gen.GetFrameRequestObject) (gen.GetFrameResponseObject, error) {
	f, err := h.ops.Get(ctx, entity.NewID[frametest.FrameKind](req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetFrame200JSONResponse{Id: f.ID.UUID(), Name: f.Name}, nil
}

// SearchFrames returns one page of frames.
func (h *Handler) SearchFrames(ctx context.Context, req gen.SearchFramesRequestObject) (gen.SearchFramesResponseObject, error) {
	var args pageinput.Args
	if b := req.Body; b != nil {
		args = pageinput.Args{Limit: b.Limit, Offset: b.Offset}
	}
	page, err := args.Page()
	if err != nil {
		return nil, err
	}
	res, err := h.ops.Search(ctx, page)
	if err != nil {
		return nil, err
	}
	out := gen.FramePage{Nodes: make([]gen.Frame, 0, len(res.Items)), TotalCount: res.Total}
	for _, f := range res.Items {
		out.Nodes = append(out.Nodes, gen.Frame{Id: f.ID.UUID(), Name: f.Name})
	}
	return gen.SearchFrames200JSONResponse(out), nil
}
