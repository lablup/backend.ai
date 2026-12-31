package modeldeploymentsrest

import (
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// CreateInput converts the body of a create. A component of a deployment group is converted
// with it too.
func CreateInput(b gen.CreateModelDeploymentInput) (deployment.CreateInput, error) {
	op := errcode.Create
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId),
		Name:      b.Name,
		Strategy:  b.Strategy,
	}
	if b.Tags != nil {
		in.Tags = *b.Tags
	}
	var err error
	// Without a resource group or a first revision the recipe gives them.
	switch {
	case b.ResourceGroupId != nil:
		if in.ResourceGroupID, err = deploymentapi.ResourceGroup("resource_group_id", *b.ResourceGroupId); err != nil {
			return in, err
		}
	case b.Recipe == nil:
		return in, deploymentapi.InvalidInput(op, "resource_group_id is needed without recipe")
	}
	if b.IngressFrontends != nil {
		in.Frontends = frontendInputs(*b.IngressFrontends)
	}
	if in.ReplicaCount, err = deploymentapi.Int32Ptr(op, "replica_count", b.ReplicaCount); err != nil {
		return in, err
	}
	if in.RevisionHistoryLimit, err = deploymentapi.Int32Ptr(op, "revision_history_limit", b.RevisionHistoryLimit); err != nil {
		return in, err
	}
	if in.StrategySettings, err = deploymentapi.RawJSON(op, "strategy_settings", b.StrategySettings); err != nil {
		return in, err
	}
	if b.AgentIds != nil {
		for _, id := range *b.AgentIds {
			in.AgentIDs = append(in.AgentIDs, entity.NewID[entity.AgentKind](id))
		}
	}
	var first gen.InitialModelRevisionInput
	switch {
	case b.InitialRevision != nil:
		first = *b.InitialRevision
	case b.Recipe == nil:
		return in, deploymentapi.InvalidInput(op, "initial_revision is needed without recipe")
	}
	if in.Revision, err = revisionInput(op, first); err != nil {
		return in, err
	}
	if b.Recipe != nil {
		in.RecipeDeviceModelID = idPtrIn[devicemodelentity.Kind](b.Recipe.DeviceModelId)
		if in.Recipe, err = recipeRequest(*b.Recipe, op); err != nil {
			return in, err
		}
	}
	in.Revision.Activate = true
	return in, nil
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

// revisionInput converts the first model revision of a create.
func revisionInput(op errcode.Operation, b gen.InitialModelRevisionInput) (deployment.RevisionInput, error) {
	var in deployment.RevisionInput
	var err error
	if b.RevisionPresetId != nil {
		id := entity.NewID[entity.DeploymentPresetKind](*b.RevisionPresetId)
		in.PresetID = &id
	}
	if b.RuntimeVariantId != nil {
		id := entity.NewID[entity.RuntimeVariantKind](*b.RuntimeVariantId)
		in.RuntimeVariantID = &id
	}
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
	// An empty list is kept apart from one left out: it replaces that of a recipe.
	if b.ResourceSlots != nil {
		in.Slots = make([]deployment.SlotInput, 0, len(*b.ResourceSlots))
		for _, s := range *b.ResourceSlots {
			in.Slots = append(in.Slots, deployment.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
		}
	}
	if b.PresetValues != nil {
		in.PresetValues = make([]deployment.PresetValueInput, 0, len(*b.PresetValues))
		for _, v := range *b.PresetValues {
			in.PresetValues = append(in.PresetValues, deployment.PresetValueInput{
				RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](v.RuntimeVariantPresetId), Value: v.Value,
			})
		}
	}
	if in.ResourceOpts, err = deploymentapi.RawJSON(op, "resource_opts", b.ResourceOpts); err != nil {
		return in, err
	}
	if in.Environ, err = deploymentapi.RawJSON(op, "environ", b.Environ); err != nil {
		return in, err
	}
	if in.ModelDefinition, err = deploymentapi.RawJSON(op, "model_definition", b.ModelDefinition); err != nil {
		return in, err
	}
	if m := b.ModelMountConfig; m != nil {
		mount := deployment.ModelMountInput{
			VFolderID: entity.NewID[entity.VFolderKind](m.VfolderId), Destination: m.MountDestination, Subpath: m.Subpath, DefinitionPath: m.DefinitionPath,
		}
		if m.Permission != nil {
			if mount.Permission, err = deploymentapi.MountPermission(op, string(*m.Permission)); err != nil {
				return in, err
			}
		}
		in.ModelMount = &mount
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

// addRevisionInput converts the body of a new model revision: that of the first model
// revision with activate.
func addRevisionInput(b gen.AddModelRevisionInput) (deployment.AddModelRevisionInput, error) {
	rev, err := revisionInput(errcode.Update, gen.InitialModelRevisionInput{
		RevisionPresetId: b.RevisionPresetId, RuntimeVariantId: b.RuntimeVariantId, ImageId: b.ImageId, ClusterMode: b.ClusterMode,
		ClusterSize: b.ClusterSize, DeviceModelId: b.DeviceModelId, ResourceSlots: b.ResourceSlots, ResourceOpts: b.ResourceOpts, Environ: b.Environ,
		PresetValues: b.PresetValues, ModelMountConfig: b.ModelMountConfig, ModelDefinition: b.ModelDefinition, Mounts: b.Mounts,
	})
	rev.Activate = b.Activate != nil && *b.Activate
	out := deployment.AddModelRevisionInput{Revision: rev}
	if err == nil && b.Recipe != nil {
		out.RecipeDeviceModelID = idPtrIn[devicemodelentity.Kind](b.Recipe.DeviceModelId)
		out.Recipe, err = recipeRequest(*b.Recipe, errcode.Update)
	}
	return out, err
}

// recipeRequest converts the recipe of a create or of a new model revision.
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
	out.Inputs, err = recipeapi.Inputs(recipeapi.Request{Type: entity.DeploymentKind{}.Type(), Op: op}, *in.Inputs)
	return out, err
}

// updateInput converts the body of an update.
func updateInput(b gen.UpdateModelDeploymentInput) (deployment.ModelUpdateInput, error) {
	var in deployment.ModelUpdateInput
	op := errcode.Update
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Strategy != nil {
		in.Strategy = patch.Set(*b.Strategy)
	}
	settings, err := deploymentapi.RawJSON(op, "strategy_settings", b.StrategySettings)
	if err != nil {
		return in, err
	}
	if settings != nil {
		in.StrategySettings = patch.Set(settings)
	}
	limit, err := deploymentapi.Int32Ptr(op, "revision_history_limit", b.RevisionHistoryLimit)
	if err != nil {
		return in, err
	}
	if limit != nil {
		in.RevisionHistoryLimit = patch.Set(*limit)
	}
	timeout, err := deploymentapi.Int32Ptr(op, "deploying_timeout_seconds", b.DeployingTimeoutSeconds)
	if err != nil {
		return in, err
	}
	if timeout != nil {
		in.DeployingTimeoutSecs = patch.Set(*timeout)
	}
	return in, nil
}

// idPtrIn is the id a request names, nil for none.
func idPtrIn[K entity.Kind](id *openapi_types.UUID) *entity.ID[K] {
	if id == nil {
		return nil
	}
	return new(entity.NewID[K](*id))
}
