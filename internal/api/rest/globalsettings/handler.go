package globalsettingsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/globalsettingsapi"
	"github.com/lablup/backend.ai/internal/api/rest/globalsettings/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/patch"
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

// UpdateGlobalSettings changes the values sent.
func (h *Handler) UpdateGlobalSettings(ctx context.Context, req gen.UpdateGlobalSettingsRequestObject) (gen.UpdateGlobalSettingsResponseObject, error) {
	var in globalsettings.UpdateInput
	if n := req.Body.MaxAccessTokenLifetimeDays; n != nil {
		in.MaxAccessTokenLifetimeDays = patch.Set(*n)
	}
	v, err := h.ops.Update(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateGlobalSettings200JSONResponse(response(v)), nil
}

// GetGlobalSettings reads the global values.
func (h *Handler) GetGlobalSettings(ctx context.Context, _ gen.GetGlobalSettingsRequestObject) (gen.GetGlobalSettingsResponseObject, error) {
	v, err := h.ops.Read(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetGlobalSettings200JSONResponse(response(v)), nil
}

func response(v globalsettings.Settings) gen.GlobalSettings {
	return gen.GlobalSettings{MaxAccessTokenLifetimeDays: v.MaxAccessTokenLifetimeDays, UpdatedAt: v.UpdatedAt}
}
