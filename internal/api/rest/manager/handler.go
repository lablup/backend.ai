package managerrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/manager/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/buildinfo"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	info buildinfo.Info
}

// Mount registers the routes of the tag on mux below baseURL.
func Mount(mux *http.ServeMux, baseURL string, info buildinfo.Info, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{info: info}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// GetManagerVersion answers the version and the commit of the binary. The route is open: the
// caller needs no login.
func (h *Handler) GetManagerVersion(_ context.Context, _ gen.GetManagerVersionRequestObject) (gen.GetManagerVersionResponseObject, error) {
	return gen.GetManagerVersion200JSONResponse(gen.ManagerVersion{Version: h.info.Version, Commit: h.info.Commit}), nil
}
