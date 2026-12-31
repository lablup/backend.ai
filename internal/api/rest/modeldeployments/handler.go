package modeldeploymentsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops deploymentapi.Models
	// recipes reads the recipes the revisions started from.
	recipes recipeapi.RevisionReader
}

// Stores are the stores the handlers of the tag call.
type Stores struct {
	Deployments deploymentapi.Models
	// Recipes reads the recipes the revisions started from.
	Recipes recipeapi.RevisionReader
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, st Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: st.Deployments, recipes: st.Recipes}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
		Middlewares: []gen.MiddlewareFunc{problem.RejectFields(problem.Removed{
			Method: http.MethodPost, Path: baseURL + "/v2/model-deployments",
			Message: "open_to_public and route_port are not taken: list the addresses in ingress_frontends",
			Fields:  []string{"open_to_public", "route_port"},
		})},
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
	items, err := h.revisionResponses(ctx, res.Items)
	if err != nil {
		return nil, err
	}
	out := gen.ModelRevisionPage{Items: items, TotalCount: res.Total}
	return gen.SearchModelRevisionsOfModelDeployment200JSONResponse(out), nil
}

// AddModelRevision makes a model revision and its deployment revision.
func (h *Handler) AddModelRevision(ctx context.Context, req gen.AddModelRevisionRequestObject) (gen.AddModelRevisionResponseObject, error) {
	in, err := addRevisionInput(*req.Body)
	if err != nil {
		return nil, err
	}
	in.ModelDeploymentID = modelDeploymentID(req.ModelDeploymentId)
	v, err := h.ops.AddModelRevision(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.revisionResponses(ctx, []deployment.ModelRevision{v})
	if err != nil {
		return nil, err
	}
	return gen.AddModelRevision201JSONResponse(out[0]), nil
}

// ActivateModelRevision activates the deployment revision of a model revision.
func (h *Handler) ActivateModelRevision(ctx context.Context, req gen.ActivateModelRevisionRequestObject) (gen.ActivateModelRevisionResponseObject, error) {
	m, err := h.ops.ActivateModelRevision(ctx, deployment.ActivateModelInput{
		ModelDeploymentID: modelDeploymentID(req.ModelDeploymentId),
		RevisionID:        entity.NewFieldID[deployment.ModelRevisionKind](req.Body.RevisionId),
	})
	if err != nil {
		return nil, err
	}
	return gen.ActivateModelRevision202JSONResponse(response(m)), nil
}

// UpdateModelDeployment changes a model deployment.
func (h *Handler) UpdateModelDeployment(ctx context.Context, req gen.UpdateModelDeploymentRequestObject) (gen.UpdateModelDeploymentResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	m, err := h.ops.UpdateModel(ctx, modelDeploymentID(req.ModelDeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateModelDeployment200JSONResponse(response(m)), nil
}

// PartialBulkUpdateModelDeployment changes several model deployments.
func (h *Handler) PartialBulkUpdateModelDeployment(ctx context.Context, req gen.PartialBulkUpdateModelDeploymentRequestObject) (gen.PartialBulkUpdateModelDeploymentResponseObject, error) {
	items := make([]deployment.ModelUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = deployment.ModelUpdateItem{ID: modelDeploymentID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdateModel(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateModelDeployment200JSONResponse(bulkResponse(res)), nil
}

// TerminateModelDeployment requests the termination of the deployment of a model deployment.
func (h *Handler) TerminateModelDeployment(ctx context.Context, req gen.TerminateModelDeploymentRequestObject) (gen.TerminateModelDeploymentResponseObject, error) {
	var in deployment.TerminateInput
	if req.Body != nil && req.Body.Force != nil {
		in.Force = *req.Body.Force
	}
	m, err := h.ops.TerminateModel(ctx, modelDeploymentID(req.ModelDeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.TerminateModelDeployment202JSONResponse(response(m)), nil
}

// PartialBulkTerminateModelDeployment requests the termination of several model deployments.
func (h *Handler) PartialBulkTerminateModelDeployment(ctx context.Context, req gen.PartialBulkTerminateModelDeploymentRequestObject) (gen.PartialBulkTerminateModelDeploymentResponseObject, error) {
	in := deployment.BulkTerminateModelInput{IDs: make([]entity.DeploymentID, len(req.Body.Ids))}
	for i, id := range req.Body.Ids {
		in.IDs[i] = modelDeploymentID(id)
	}
	in.Force = req.Body.Force != nil && *req.Body.Force
	res, err := h.ops.PartialBulkTerminateModel(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkTerminateModelDeployment202JSONResponse(bulkResponse(res)), nil
}

// PurgeModelDeployment deletes a model deployment and its deployment.
func (h *Handler) PurgeModelDeployment(ctx context.Context, req gen.PurgeModelDeploymentRequestObject) (gen.PurgeModelDeploymentResponseObject, error) {
	m, err := h.ops.PurgeModel(ctx, modelDeploymentID(req.ModelDeploymentId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeModelDeployment200JSONResponse(response(m)), nil
}

func modelDeploymentID(id openapi_types.UUID) entity.DeploymentID {
	return entity.NewID[entity.DeploymentKind](id)
}
