package kernelgroupsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/kernelgroups/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Handler implements the generated strict server interface of the tag. No store reads the
// rows of the tag yet, so every operation answers not implemented.
type Handler struct{}

// Mount registers the routes of the tag on mux below baseURL. It is the line the routes of
// the manager app add for the tag.
func Mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

func unsupported() error {
	return session.NotSupported(errcode.Read, "the nested reads of a kernel group")
}

// SearchKernelGroupEnvironsOfKernelGroup is not supported yet.
func (h *Handler) SearchKernelGroupEnvironsOfKernelGroup(context.Context, gen.SearchKernelGroupEnvironsOfKernelGroupRequestObject) (gen.SearchKernelGroupEnvironsOfKernelGroupResponseObject, error) {
	return nil, unsupported()
}

// SearchKernelGroupResourceSlotsOfKernelGroup is not supported yet.
func (h *Handler) SearchKernelGroupResourceSlotsOfKernelGroup(context.Context, gen.SearchKernelGroupResourceSlotsOfKernelGroupRequestObject) (gen.SearchKernelGroupResourceSlotsOfKernelGroupResponseObject, error) {
	return nil, unsupported()
}

// SearchKernelGroupVFolderMountsOfKernelGroup is not supported yet.
func (h *Handler) SearchKernelGroupVFolderMountsOfKernelGroup(context.Context, gen.SearchKernelGroupVFolderMountsOfKernelGroupRequestObject) (gen.SearchKernelGroupVFolderMountsOfKernelGroupResponseObject, error) {
	return nil, unsupported()
}
