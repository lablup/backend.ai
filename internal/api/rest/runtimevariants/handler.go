package runtimevariantsrest

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/runtimevariants/gen"
	"github.com/lablup/backend.ai/internal/api/runtimevariantapi"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// Ops are the operations of the tag: the runtime variants and their presets.
type Ops struct {
	Variants runtimevariantapi.VariantOps
	Presets  runtimevariantapi.PresetOps
}

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	variants runtimevariantapi.VariantOps
	presets  runtimevariantapi.PresetOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{variants: ops.Variants, presets: ops.Presets},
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
