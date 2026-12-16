package metricpresetsrest

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/api/metricpresetcategoryapi"
	"github.com/lablup/backend.ai/internal/api/rest/metricpresets/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// Ops are the operations of the tag: the presets, the categories and the runs of a preset.
type Ops struct {
	Presets    metricpresetapi.Ops
	Categories metricpresetcategoryapi.Ops
	Runner     metricpresetapi.Runner
}

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	presets    metricpresetapi.Ops
	categories metricpresetcategoryapi.Ops
	runner     metricpresetapi.Runner
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{presets: ops.Presets, categories: ops.Categories, runner: ops.Runner},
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
