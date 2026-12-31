package deploymentgroupsrest

import (
	"context"
	"encoding/json"
	"slices"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/rest/deploymentgroups/gen"
	deploymentsrest "github.com/lablup/backend.ai/internal/api/rest/deployments"
	deploymentsgen "github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	modeldeploymentsrest "github.com/lablup/backend.ai/internal/api/rest/modeldeployments"
	modeldeploymentsgen "github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// CreateDeploymentGroup makes a group with its components.
func (h *Handler) CreateDeploymentGroup(ctx context.Context, req gen.CreateDeploymentGroupRequestObject) (gen.CreateDeploymentGroupResponseObject, error) {
	b := req.Body
	in := deployment.CreateDeploymentGroupInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), Name: b.Name,
		Components: make([]deployment.DeploymentGroupComponentInput, len(b.Components)),
	}
	var err error
	if in.DependencyTimeoutSeconds, err = deploymentapi.Int32Ptr(errcode.Create, "dependency_timeout_seconds", b.DependencyTimeoutSeconds); err != nil {
		return nil, err
	}
	for i, c := range b.Components {
		if in.Components[i], err = componentInput(b.ProjectId, c); err != nil {
			return nil, err
		}
	}
	g, err := h.ops.CreateDeploymentGroup(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateDeploymentGroup201JSONResponse(response(g)), nil
}

// AddDeploymentGroupComponent adds a component to a group.
func (h *Handler) AddDeploymentGroupComponent(ctx context.Context, req gen.AddDeploymentGroupComponentRequestObject) (gen.AddDeploymentGroupComponentResponseObject, error) {
	component, err := componentInput(req.Body.ProjectId, req.Body.Component)
	if err != nil {
		return nil, err
	}
	g, err := h.ops.AddDeploymentGroupComponent(ctx, deployment.AddDeploymentGroupComponentInput{
		GroupID: groupID(req.DeploymentGroupId), Component: component,
	})
	if err != nil {
		return nil, err
	}
	return gen.AddDeploymentGroupComponent201JSONResponse(response(g)), nil
}

// RemoveDeploymentGroupComponent removes a component: 200 when it is deleted, 202 while the
// worker ends its deployment.
func (h *Handler) RemoveDeploymentGroupComponent(ctx context.Context, req gen.RemoveDeploymentGroupComponentRequestObject) (gen.RemoveDeploymentGroupComponentResponseObject, error) {
	g, err := h.ops.RemoveDeploymentGroupComponent(ctx, deployment.RemoveDeploymentGroupComponentInput{
		GroupID: groupID(req.DeploymentGroupId), Name: req.ComponentName,
	})
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(g.Components, func(c deployment.DeploymentGroupComponent) bool { return c.Name == req.ComponentName }) {
		return gen.RemoveDeploymentGroupComponent202JSONResponse(response(g)), nil
	}
	return gen.RemoveDeploymentGroupComponent200JSONResponse(response(g)), nil
}

// TerminateDeploymentGroup requests the termination of a group.
func (h *Handler) TerminateDeploymentGroup(ctx context.Context, req gen.TerminateDeploymentGroupRequestObject) (gen.TerminateDeploymentGroupResponseObject, error) {
	g, err := h.ops.TerminateDeploymentGroup(ctx, groupID(req.DeploymentGroupId))
	if err != nil {
		return nil, err
	}
	return gen.TerminateDeploymentGroup202JSONResponse(response(g)), nil
}

// PartialBulkTerminateDeploymentGroup requests the termination of several groups.
func (h *Handler) PartialBulkTerminateDeploymentGroup(ctx context.Context, req gen.PartialBulkTerminateDeploymentGroupRequestObject) (gen.PartialBulkTerminateDeploymentGroupResponseObject, error) {
	ids := make([]deploymentgroup.DeploymentGroupID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = groupID(id)
	}
	res, err := h.ops.PartialBulkTerminateDeploymentGroup(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkDeploymentGroupPayload{
		Successes: make([]gen.DeploymentGroup, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, len(res.Failed)),
	}
	for i, g := range res.Successes {
		out.Successes[i] = response(g)
	}
	for i, f := range res.Failed {
		out.Failed[i] = gen.PartialBulkFailure{Id: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)}
	}
	return gen.PartialBulkTerminateDeploymentGroup202JSONResponse(out), nil
}

// PurgeDeploymentGroup deletes a terminated group.
func (h *Handler) PurgeDeploymentGroup(ctx context.Context, req gen.PurgeDeploymentGroupRequestObject) (gen.PurgeDeploymentGroupResponseObject, error) {
	g, err := h.ops.PurgeDeploymentGroup(ctx, groupID(req.DeploymentGroupId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeDeploymentGroup200JSONResponse(response(g)), nil
}

func groupID(id openapi_types.UUID) deploymentgroup.DeploymentGroupID {
	return entity.NewID[deploymentgroup.Kind](id)
}

// componentInput converts a component of a request. The creation of its kind is converted by
// the handler of that kind: its body holds the fields of the component and the project.
func componentInput(project openapi_types.UUID, b gen.DeploymentGroupComponentInput) (deployment.DeploymentGroupComponentInput, error) {
	out := deployment.DeploymentGroupComponentInput{Name: b.Name}
	if b.DependsOn != nil {
		out.DependsOn = *b.DependsOn
	}
	var err error
	switch {
	case b.Deployment != nil && b.ModelDeployment == nil:
		var body deploymentsgen.CreateDeploymentInput
		out.Kind = deployment.ComponentDeployment
		if err := sameFields(b.Deployment, &body); err != nil {
			return out, err
		}
		body.ProjectId = project
		out.Create, err = deploymentsrest.CreateInput(body)
	case b.ModelDeployment != nil && b.Deployment == nil:
		var body modeldeploymentsgen.CreateModelDeploymentInput
		out.Kind = deployment.ComponentModelDeployment
		if err := sameFields(b.ModelDeployment, &body); err != nil {
			return out, err
		}
		body.ProjectId = project
		out.Create, err = modeldeploymentsrest.CreateInput(body)
	default:
		return out, deploymentapi.InvalidInput(errcode.Create, "a component takes one of deployment and model_deployment")
	}
	if err != nil {
		return out, err
	}
	// An empty list is kept apart from one left out: it asks for no address.
	if b.IngressFrontends != nil {
		out.Create.Frontends = make([]deployment.FrontendInput, len(*b.IngressFrontends))
		for i, f := range *b.IngressFrontends {
			out.Create.Frontends[i] = deployment.FrontendInput{
				GroupID: entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupId), TargetPort: f.TargetPort,
			}
		}
	}
	return out, nil
}

// sameFields copies from into the body of another tag, which names the fields the same.
// TestAComponentHoldsFieldsOfTheCreationOfItsKind holds the two together.
func sameFields[F, T any](from F, to *T) error {
	raw, err := json.Marshal(from)
	if err == nil {
		err = json.Unmarshal(raw, to)
	}
	if err != nil {
		return deploymentapi.InvalidInput(errcode.Create, "a component cannot be read")
	}
	return nil
}
