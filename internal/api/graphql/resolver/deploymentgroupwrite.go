package resolver

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func deploymentGroupCreateInput(in gen.CreateDeploymentGroupInput) (deployment.CreateDeploymentGroupInput, error) {
	out := deployment.CreateDeploymentGroupInput{
		ProjectID: entity.NewID[entity.ProjectKind](in.ProjectID), Name: in.Name,
		Components: make([]deployment.DeploymentGroupComponentInput, len(in.Components)),
	}
	var err error
	if out.DependencyTimeoutSeconds, err = optInt32(errcode.Create, "dependencyTimeoutSeconds", in.DependencyTimeoutSeconds); err != nil {
		return out, err
	}
	for i, c := range in.Components {
		if out.Components[i], err = deploymentGroupComponentInput(in.ProjectID, *c); err != nil {
			return out, err
		}
	}
	return out, nil
}

// deploymentGroupComponentInput converts a component of a request. The creation of its kind is
// converted as that of createDeployment or createModelDeployment in the project of the group.
func deploymentGroupComponentInput(project uuid.UUID, in gen.DeploymentGroupComponentInput) (deployment.DeploymentGroupComponentInput, error) {
	out := deployment.DeploymentGroupComponentInput{Name: in.Name, DependsOn: in.DependsOn}
	var err error
	switch {
	case in.Deployment != nil && in.ModelDeployment == nil:
		d := in.Deployment
		out.Kind = deployment.ComponentDeployment
		out.Create, err = deploymentCreateInput(gen.CreateDeploymentInput{
			ProjectID: project, ResourceGroupID: &d.ResourceGroupID, Name: d.Name, Tags: d.Tags, ReplicaCount: d.ReplicaCount,
			Strategy: d.Strategy, StrategySettings: d.StrategySettings, RevisionHistoryLimit: d.RevisionHistoryLimit,
			AgentIds: d.AgentIds, InitialRevision: d.InitialRevision,
		}, writtenValue{}, deploymentInputs(errcode.Create))
	case in.ModelDeployment != nil && in.Deployment == nil:
		m := in.ModelDeployment
		out.Kind = deployment.ComponentModelDeployment
		out.Create, err = modelCreateInput(gen.CreateModelDeploymentInput{
			ProjectID: project, ResourceGroupID: &m.ResourceGroupID, Name: m.Name, Tags: m.Tags, ReplicaCount: m.ReplicaCount,
			Strategy: m.Strategy, StrategySettings: m.StrategySettings, RevisionHistoryLimit: m.RevisionHistoryLimit,
			AgentIds: m.AgentIds, InitialRevision: m.InitialRevision,
		}, writtenValue{})
	default:
		return out, deploymentapi.InvalidInput(errcode.Create, "a component takes one of deployment and modelDeployment")
	}
	if err != nil {
		return out, err
	}
	// An empty list is kept apart from one left out: it asks for no address.
	if in.IngressFrontends != nil {
		out.Create.Frontends = make([]deployment.FrontendInput, len(in.IngressFrontends))
		for i, f := range in.IngressFrontends {
			out.Create.Frontends[i] = deployment.FrontendInput{
				GroupID: entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupID), TargetPort: f.TargetPort,
			}
		}
	}
	return out, nil
}

// deploymentGroupInputError names the fields of an error of a write as the GraphQL inputs do.
func deploymentGroupInputError(err error) error {
	var fields entityext.FieldErrors
	if errors.As(err, &fields) {
		names := strings.NewReplacer("ingress_frontends", "ingressFrontends", "ingress_gateway_group_id", "ingressGatewayGroupId",
			"target_port", "targetPort", "open_to_public", "openToPublic", "route_port", "routePort",
			"model_deployment", "modelDeployment", "initial_revision", "initialRevision",
			"revision_preset_id", "revisionPresetId")
		for i := range fields {
			fields[i].Path = names.Replace(fields[i].Path)
		}
	}
	return err
}

// deploymentGroupWritten is the node of a group a write answers, or its error.
func deploymentGroupWritten(g deployment.DeploymentGroup, err error) (*gen.DeploymentGroup, error) {
	if err != nil {
		return nil, deploymentGroupInputError(err)
	}
	return deploymentGroupNode(g), nil
}

func deploymentGroupBulkTerminate(ctx context.Context, ops deploymentapi.Ops, ids []uuid.UUID) (*gen.PartialBulkDeploymentGroupPayload, error) {
	in := make([]deploymentgroup.DeploymentGroupID, len(ids))
	for i, id := range ids {
		in[i] = deploymentGroupID(id)
	}
	res, err := ops.PartialBulkTerminateDeploymentGroup(ctx, in)
	if err != nil {
		return nil, err
	}
	return deploymentGroupPayload(res), nil
}

func deploymentGroupPayload(res query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup]) *gen.PartialBulkDeploymentGroupPayload {
	out := &gen.PartialBulkDeploymentGroupPayload{
		Successes: make([]*gen.DeploymentGroup, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, g := range res.Successes {
		out.Successes = append(out.Successes, deploymentGroupNode(g))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}
