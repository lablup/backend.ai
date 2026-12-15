package appconfigsrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/rest/appconfigs/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops appconfigapi.MergedOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops appconfigapi.MergedOps, v *validate.Validator) {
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

// GetMyAppConfigs reads the merged settings of the caller.
func (h *Handler) GetMyAppConfigs(ctx context.Context, req gen.GetMyAppConfigsRequestObject) (gen.GetMyAppConfigsResponseObject, error) {
	res, err := h.ops.ReadMerged(ctx, req.Body.Names)
	if err != nil {
		return nil, err
	}
	return gen.GetMyAppConfigs200JSONResponse(list(res)), nil
}

// GetPublicAppConfigs is not implemented: the read needs no login, and the pipeline reads
// only for a logged-in user.
func (h *Handler) GetPublicAppConfigs(context.Context, gen.GetPublicAppConfigsRequestObject) (gen.GetPublicAppConfigsResponseObject, error) {
	return nil, errcode.NewEntity(appconfig.FragmentType(), errcode.Read, errcode.NotImplemented).WithMsg("the public read of app configs is not implemented")
}

func list(res []appconfig.Merged) gen.AppConfigList {
	out := gen.AppConfigList{Items: make([]gen.AppConfig, len(res))}
	for i, m := range res {
		out.Items[i] = gen.AppConfig{Name: m.Name, Settings: json.RawMessage(m.Settings)}
	}
	return out
}
