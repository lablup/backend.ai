package globalsettingsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/globalsettingsapi"
	"github.com/lablup/backend.ai/internal/api/rest/globalsettings/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops globalsettingsapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL.
func Mount(mux *http.ServeMux, baseURL string, ops globalsettingsapi.Ops, v *validate.Validator) {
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

// GetGlobalSettings reads the global values.
func (h *Handler) GetGlobalSettings(ctx context.Context, _ gen.GetGlobalSettingsRequestObject) (gen.GetGlobalSettingsResponseObject, error) {
	v, err := h.ops.Read(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetGlobalSettings200JSONResponse(gen.GlobalSettings{
		MaxAccessTokenLifetimeDays: v.MaxAccessTokenLifetimeDays,
		UpdatedAt:                  v.UpdatedAt,
	}), nil
}
