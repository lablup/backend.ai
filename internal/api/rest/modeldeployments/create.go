package modeldeploymentsrest

import (
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// createInput converts the body of a create.
func createInput(b gen.CreateModelDeploymentInput) (deployment.CreateInput, error) {
	op := errcode.Create
	in := deployment.CreateInput{
		ProjectID:       entity.NewID[entity.ProjectKind](b.ProjectId),
		ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
		Name:            b.Name,
		OpenToPublic:    b.OpenToPublic,
		Strategy:        b.Strategy,
	}
	if b.Tags != nil {
		in.Tags = *b.Tags
	}
	var err error
	if in.RoutePort, err = deploymentapi.Int32Ptr(op, "route_port", b.RoutePort); err != nil {
		return in, err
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
	if b.InitialRevision == nil {
		return in, deploymentapi.InvalidInput(op, "initial_revision is needed")
	}
	if in.Revision, err = revisionInput(op, *b.InitialRevision); err != nil {
		return in, err
	}
	in.Revision.Activate = true
	return in, nil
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
	if b.ResourceSlots != nil {
		for _, s := range *b.ResourceSlots {
			in.Slots = append(in.Slots, deployment.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
		}
	}
	if b.PresetValues != nil {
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
	m := b.ModelMountConfig
	mount := deployment.ModelMountInput{
		VFolderID: entity.NewID[entity.VFolderKind](m.VfolderId), Destination: m.MountDestination, Subpath: m.Subpath, DefinitionPath: m.DefinitionPath,
	}
	if m.Permission != nil {
		if mount.Permission, err = deploymentapi.MountPermission(op, string(*m.Permission)); err != nil {
			return in, err
		}
	}
	in.ModelMount = &mount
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
	return deployment.AddModelRevisionInput{Revision: rev}, err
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
