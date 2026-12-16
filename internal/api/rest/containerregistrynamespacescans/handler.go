package containerregistrynamespacescansrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespacescans/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops registryapi.ScanOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops registryapi.ScanOps, v *validate.Validator) {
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

// GetContainerRegistryNamespaceScan reads one scan.
func (h *Handler) GetContainerRegistryNamespaceScan(ctx context.Context, req gen.GetContainerRegistryNamespaceScanRequestObject) (gen.GetContainerRegistryNamespaceScanResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](req.ContainerRegistryNamespaceScanId))
	if err != nil {
		return nil, err
	}
	return gen.GetContainerRegistryNamespaceScan200JSONResponse(response(v)), nil
}

func response(v registrynamespace.Scan) gen.ContainerRegistryNamespaceScan {
	out := gen.ContainerRegistryNamespaceScan{
		Id:           v.ID.UUID(),
		NamespaceId:  v.NamespaceID.UUID(),
		Reference:    v.Reference,
		ScannedCount: v.ScannedCount,
		SkippedCount: v.SkippedCount,
		FailedCount:  v.FailedCount,
		State:        gen.ContainerRegistryNamespaceScanState(v.State),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if v.DesiredState != registrynamespace.ScanNoRequest {
		d := gen.ContainerRegistryNamespaceScanDesiredState(v.DesiredState)
		out.DesiredState = &d
	}
	return out
}
