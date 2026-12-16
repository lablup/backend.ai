package idlecheckersrest

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	"github.com/lablup/backend.ai/internal/api/rest/idlecheckers/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops idlecheckerapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops idlecheckerapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops},
		[]gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  problem.RequestError,
			ResponseErrorHandlerFunc: problem.ResponseError,
		})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}
