package kernelsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/kernels/gen"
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

func unsupported() error { return session.NotSupported(errcode.Read, "the kernel search") }

// AdminSearchKernels is not supported yet.
func (h *Handler) AdminSearchKernels(context.Context, gen.AdminSearchKernelsRequestObject) (gen.AdminSearchKernelsResponseObject, error) {
	return nil, unsupported()
}

// GetKernel is not supported yet.
func (h *Handler) GetKernel(context.Context, gen.GetKernelRequestObject) (gen.GetKernelResponseObject, error) {
	return nil, unsupported()
}
