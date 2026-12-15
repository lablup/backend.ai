package metricpresetsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/api/metricpresetcategoryapi"
	"github.com/lablup/backend.ai/internal/api/rest/metricpresets/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// Ops are the operations of the tag: the presets and the categories.
type Ops struct {
	Presets    metricpresetapi.Ops
	Categories metricpresetcategoryapi.Ops
}

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	presets    metricpresetapi.Ops
	categories metricpresetcategoryapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{presets: ops.Presets, categories: ops.Categories},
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

func notImplemented(what string) error {
	return errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.NotImplemented).WithMsg(what + " is not implemented")
}

// AdminExecuteMetricPreset is not implemented: the query of the metric store is not part of the
// entity.
func (h *Handler) AdminExecuteMetricPreset(context.Context, gen.AdminExecuteMetricPresetRequestObject) (gen.AdminExecuteMetricPresetResponseObject, error) {
	return nil, notImplemented("the execute of a metric preset")
}

// ScopedExecuteMetricPreset is not implemented, as AdminExecuteMetricPreset.
func (h *Handler) ScopedExecuteMetricPreset(context.Context, gen.ScopedExecuteMetricPresetRequestObject) (gen.ScopedExecuteMetricPresetResponseObject, error) {
	return nil, notImplemented("the scoped execute of a metric preset")
}

// AdminPreviewMetricPreset is not implemented, as AdminExecuteMetricPreset.
func (h *Handler) AdminPreviewMetricPreset(context.Context, gen.AdminPreviewMetricPresetRequestObject) (gen.AdminPreviewMetricPresetResponseObject, error) {
	return nil, notImplemented("the preview of a metric preset")
}
