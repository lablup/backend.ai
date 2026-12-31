package deploymentsrest

import (
	"context"
	"encoding/json"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// CreateDeployment makes a deployment with its first revision.
func (h *Handler) CreateDeployment(ctx context.Context, req gen.CreateDeploymentRequestObject) (gen.CreateDeploymentResponseObject, error) {
	in, err := CreateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	d, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateDeployment201JSONResponse(response(d)), nil
}

// CreateInput converts the body of a create. A component of a deployment group is converted
// with it too.
func CreateInput(b gen.CreateDeploymentInput) (deployment.CreateInput, error) {
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId),
		Name:      b.Name,
		Strategy:  b.Strategy,
	}
	if b.Tags != nil {
		in.Tags = *b.Tags
	}
	var err error
	if b.Recipe != nil {
		if in.Recipe, err = recipeRequest(*b.Recipe, errcode.Create); err != nil {
			return in, err
		}
		in.RecipeDeviceModelID = deviceModelID(b.Recipe.DeviceModelId)
	}
	switch {
	case b.ResourceGroupId != nil:
		if in.ResourceGroupID, err = deploymentapi.ResourceGroup("resource_group_id", *b.ResourceGroupId); err != nil {
			return in, err
		}
	case b.Recipe == nil:
		return in, deploymentapi.InvalidInput(errcode.Create, "resource_group_id is needed without recipe")
	}
	if b.IngressFrontends != nil {
		in.Frontends = frontendInputs(*b.IngressFrontends)
	}
	if in.ReplicaCount, err = deploymentapi.Int32Ptr(errcode.Create, "replica_count", b.ReplicaCount); err != nil {
		return in, err
	}
	if in.RevisionHistoryLimit, err = deploymentapi.Int32Ptr(errcode.Create, "revision_history_limit", b.RevisionHistoryLimit); err != nil {
		return in, err
	}
	if b.StrategySettings != nil {
		if in.StrategySettings, err = rawJSON(errcode.Create, "strategy_settings", *b.StrategySettings); err != nil {
			return in, err
		}
	}
	if b.AgentIds != nil {
		for _, id := range *b.AgentIds {
			in.AgentIDs = append(in.AgentIDs, entity.NewID[entity.AgentKind](id))
		}
	}
	switch {
	case b.InitialRevision != nil:
		if in.Revision, err = revisionInput(errcode.Create, *b.InitialRevision); err != nil {
			return in, err
		}
	case b.Recipe == nil:
		return in, deploymentapi.InvalidInput(errcode.Create, "initial_revision is needed without recipe")
	}
	in.Revision.Activate = true
	return in, nil
}

// ActivateDeploymentRevision makes a revision the target revision: 202, the deployment as it
// stands, which the worker deploys.
func (h *Handler) ActivateDeploymentRevision(ctx context.Context, req gen.ActivateDeploymentRevisionRequestObject) (gen.ActivateDeploymentRevisionResponseObject, error) {
	d, err := h.ops.ActivateRevision(ctx, deployment.ActivateInput{
		DeploymentID: deploymentID(req.DeploymentId),
		RevisionID:   entity.NewFieldID[deployment.RevisionKind](req.Body.RevisionId),
	})
	if err != nil {
		return nil, err
	}
	return gen.ActivateDeploymentRevision202JSONResponse(response(d)), nil
}

// frontendInputs converts the ingress frontends of a create. The list is not nil, apart from
// one left out.
func frontendInputs(in []gen.DeploymentIngressFrontendInput) []deployment.FrontendInput {
	out := make([]deployment.FrontendInput, len(in))
	for i, f := range in {
		out[i] = deployment.FrontendInput{
			GroupID:    entity.NewID[ingressgatewaygroupid.Kind](f.IngressGatewayGroupId),
			TargetPort: f.TargetPort, Subdomain: f.Subdomain, Port: f.Port,
		}
		if f.PortEnforcement != nil {
			out[i].Enforcement = deployment.PortEnforcement(*f.PortEnforcement)
		}
	}
	return out
}

// rawJSON encodes a JSON value of a request.
func rawJSON(op errcode.Operation, field string, v gen.JSON) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, deploymentapi.InvalidInput(op, field+" is not JSON")
	}
	return raw, nil
}

// revisionInput converts the revision of a request.
func revisionInput(op errcode.Operation, b gen.InitialDeploymentRevisionInput) (deployment.RevisionInput, error) {
	in := deployment.RevisionInput{
		StartupCommand: b.StartupCommand, BootstrapScript: b.BootstrapScript, CallbackURL: b.CallbackUrl,
	}
	var err error
	if b.ImageId != nil {
		id := entity.NewID[entity.ImageKind](*b.ImageId)
		in.ImageID = &id
	}
	if b.DeviceModelId != nil {
		id := entity.NewID[devicemodelentity.Kind](*b.DeviceModelId)
		in.DeviceModelID = &id
	}
	if b.ClusterMode != nil {
		m, ok := deployment.ClusterModeOf(string(*b.ClusterMode))
		if !ok {
			return in, deploymentapi.InvalidInput(op, "cluster_mode is single_node or multi_node")
		}
		in.ClusterMode = &m
	}
	if in.ClusterSize, err = deploymentapi.Int32Ptr(op, "cluster_size", b.ClusterSize); err != nil {
		return in, err
	}
	if b.TerminationGracePeriod != nil {
		g := float64(*b.TerminationGracePeriod)
		in.TerminationGracePeriod = &g
	}
	// An empty list is kept apart from one left out: it replaces that of a recipe.
	if b.ResourceSlots != nil {
		in.Slots = make([]deployment.SlotInput, 0, len(*b.ResourceSlots))
		for _, s := range *b.ResourceSlots {
			in.Slots = append(in.Slots, deployment.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
		}
	}
	for field, e := range map[string]struct {
		src *gen.JSON
		dst *json.RawMessage
	}{"resource_opts": {b.ResourceOpts, &in.ResourceOpts}, "environ": {b.Environ, &in.Environ}} {
		if e.src != nil {
			if *e.dst, err = rawJSON(op, field, *e.src); err != nil {
				return in, err
			}
		}
	}
	if err = setServing(op, b, &in); err != nil {
		return in, err
	}
	if b.Mounts != nil {
		for _, x := range *b.Mounts {
			mi := deployment.MountInput{VFolderID: entity.NewID[entity.VFolderKind](x.VfolderId), Destination: x.MountDestination, Subpath: x.Subpath}
			if x.MountPermission != nil {
				if mi.Permission, err = deploymentapi.MountPermission(op, string(*x.MountPermission)); err != nil {
					return in, err
				}
			}
			in.Mounts = append(in.Mounts, mi)
		}
	}
	return in, nil
}

// setServing converts the ports, the health check and the metrics endpoint.
func setServing(op errcode.Operation, b gen.InitialDeploymentRevisionInput, in *deployment.RevisionInput) error {
	if b.Ports != nil {
		in.Ports = make([]deployment.Port, 0, len(*b.Ports))
		for _, p := range *b.Ports {
			n, err := deploymentapi.Int32(op, "port", p.Port)
			if err != nil {
				return err
			}
			in.Ports = append(in.Ports, deployment.Port{Port: n, Protocol: deployment.PortProtocol(p.Protocol)})
		}
	}
	if m := b.MetricsEndpoint; m != nil {
		n, err := deploymentapi.Int32(op, "port", m.Port)
		if err != nil {
			return err
		}
		in.MetricsEndpoint = &deployment.MetricsEndpoint{Port: n, Path: m.Path}
	}
	h := b.HealthCheck
	if h == nil {
		return nil
	}
	port, err := deploymentapi.Int32(op, "port", h.Port)
	if err != nil {
		return err
	}
	check := deployment.HealthCheckInput{Port: port, Path: h.Path, Interval: h.Interval, InitialDelay: h.InitialDelay, MaxWaitTime: h.MaxWaitTime}
	if check.MaxRetries, err = deploymentapi.Int32Ptr(op, "max_retries", h.MaxRetries); err != nil {
		return err
	}
	if check.ExpectedStatusCode, err = deploymentapi.Int32Ptr(op, "expected_status_code", h.ExpectedStatusCode); err != nil {
		return err
	}
	in.HealthCheck = &check
	return nil
}

// recipeRequest converts the recipe of a request.
func recipeRequest(in gen.RecipeStartInput, op errcode.Operation) (*recipeentity.Request, error) {
	out := &recipeentity.Request{RecipeID: entity.NewID[recipeentity.Kind](in.RecipeId)}
	if in.RevisionId != nil {
		out.RevisionID = new(entity.NewFieldID[recipeentity.RevisionKind](*in.RevisionId))
	}
	if in.ConfigurationId != nil {
		out.ConfigurationID = new(entity.NewFieldID[recipeentity.ConfigurationKind](*in.ConfigurationId))
	}
	if in.Inputs == nil {
		return out, nil
	}
	var err error
	out.Inputs, err = recipeapi.Inputs(recipeapi.Request{Type: deployment.Type(), Op: op}, *in.Inputs)
	return out, err
}

// deviceModelID converts an optional id of a device model.
func deviceModelID(v *openapi_types.UUID) *devicemodelentity.DeviceModelID {
	if v == nil {
		return nil
	}
	return new(entity.NewID[devicemodelentity.Kind](*v))
}
