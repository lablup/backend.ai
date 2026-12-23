package modeldeploymentsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops deploymentapi.Models
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops deploymentapi.Models, v *validate.Validator) {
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

// CreateModelDeployment makes a model deployment with its first model revision.
func (h *Handler) CreateModelDeployment(ctx context.Context, req gen.CreateModelDeploymentRequestObject) (gen.CreateModelDeploymentResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	m, err := h.ops.CreateModel(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateModelDeployment201JSONResponse(response(m)), nil
}

// GetModelDeployment reads one model deployment.
func (h *Handler) GetModelDeployment(ctx context.Context, req gen.GetModelDeploymentRequestObject) (gen.GetModelDeploymentResponseObject, error) {
	m, err := h.ops.GetModel(ctx, modelDeploymentID(req.ModelDeploymentId))
	if err != nil {
		return nil, err
	}
	return gen.GetModelDeployment200JSONResponse(response(m)), nil
}

// SearchModelRevisionsOfModelDeployment reads a page of the model revisions of one model
// deployment.
func (h *Handler) SearchModelRevisionsOfModelDeployment(ctx context.Context, req gen.SearchModelRevisionsOfModelDeploymentRequestObject) (gen.SearchModelRevisionsOfModelDeploymentResponseObject, error) {
	var args pageinput.Args
	if b := req.Body; b != nil {
		args = pageinput.Args{Limit: b.Limit, Offset: b.Offset}
	}
	page, err := args.Page()
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchModelRevisions(ctx, modelDeploymentID(req.ModelDeploymentId), page, query.Skip{})
	if err != nil {
		return nil, err
	}
	out := gen.ModelRevisionPage{Items: make([]gen.ModelRevision, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, revisionResponse(v))
	}
	return gen.SearchModelRevisionsOfModelDeployment200JSONResponse(out), nil
}

func modelDeploymentID(id openapi_types.UUID) modeldeployment.ModelDeploymentID {
	return entity.NewID[modeldeployment.Kind](id)
}
