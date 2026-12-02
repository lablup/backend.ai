package rest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/frametest"
	"github.com/lablup/backend.ai/internal/api/frametest/rest/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Handler implements the generated strict server interface of the frame tag.
type Handler struct {
	svc frametest.Service
}

// Mount registers the routes of the frame tag on mux below baseURL. It is the line a
// moved tag adds to the routes of the manager app.
func Mount(mux *http.ServeMux, baseURL string, svc frametest.Service) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{svc: svc}, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// GetFrame returns one frame.
func (h *Handler) GetFrame(ctx context.Context, req gen.GetFrameRequestObject) (gen.GetFrameResponseObject, error) {
	f, err := h.svc.Get(ctx, entity.NewID[frametest.FrameKind](req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetFrame200JSONResponse{Id: f.ID.UUID(), Name: f.Name}, nil
}

// SearchFrames returns one page of frames.
func (h *Handler) SearchFrames(ctx context.Context, req gen.SearchFramesRequestObject) (gen.SearchFramesResponseObject, error) {
	var args pageinput.Args
	if b := req.Body; b != nil {
		args = pageinput.Args{Limit: b.Limit, Offset: b.Offset, First: b.First, After: b.After, Last: b.Last, Before: b.Before}
	}
	page, err := args.Page()
	if err != nil {
		return nil, err
	}
	res, err := h.svc.Search(ctx, page)
	if err != nil {
		return nil, err
	}
	out := gen.FrameSearchResult{
		Items:           make([]gen.Frame, 0, len(res.Items)),
		TotalCount:      res.Total,
		HasNextPage:     res.HasNext,
		HasPreviousPage: &res.HasPrevious,
	}
	for _, f := range res.Items {
		out.Items = append(out.Items, gen.Frame{Id: f.ID.UUID(), Name: f.Name})
	}
	if res.StartCursor != "" {
		out.StartCursor, out.EndCursor = &res.StartCursor, &res.EndCursor
	}
	return gen.SearchFrames200JSONResponse(out), nil
}
