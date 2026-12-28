package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The GraphQL type names of a model deployment and a model revision, the type names of their
// Relay ids.
const (
	modelDeploymentTypeName = "ModelDeployment"
	modelRevisionTypeName   = "ModelRevision"
)

func modelDeploymentID(id uuid.UUID) modeldeployment.ModelDeploymentID {
	return entity.NewID[modeldeployment.Kind](id)
}

func modelRevisionID(id uuid.UUID) deployment.ModelRevisionID {
	return entity.NewFieldID[deployment.ModelRevisionKind](id)
}

func modelDeploymentNode(m deployment.ModelDeployment) *gen.ModelDeployment {
	out := &gen.ModelDeployment{ID: compat.EncodeID(modelDeploymentTypeName, m.ID), EntityID: m.ID.UUID(), CreatedAt: m.CreatedAt}
	if c := m.CurrentRevisionID; c != nil {
		u := c.UUID()
		out.CurrentRevisionID = &u
	}
	return out
}

func modelRevisionNode(v deployment.ModelRevision) *gen.ModelRevision {
	m := v.ModelMount
	out := &gen.ModelRevision{
		ID: compat.EncodeRelayID(modelRevisionTypeName, v.ID.UUID()), FieldID: v.ID.UUID(), ModelDeploymentID: v.ModelDeploymentID.UUID(),
		RevisionNumber: int(v.RevisionNumber), ClusterMode: gen.ClusterMode(upper(deployment.ClusterModeName(v.ClusterMode))), ClusterSize: int(v.ClusterSize),
		CudaDevices:  int(v.CudaDevices),
		ResourceOpts: jsonValue(v.ResourceOpts), Environ: jsonValue(v.Environ), ImageID: uuidOf(v.ImageID),
		RuntimeVariantID: uuidOf(v.RuntimeVariantID), RevisionPresetID: uuidOf(v.RevisionPresetID),
		ModelDefinitionOverride: jsonValue(v.ModelDefinitionOverride), DeviceModelID: uuidOf(v.DeviceModelID), CreatedAt: v.CreatedAt,
		ModelMountConfig: &gen.ModelMountConfig{
			VfolderID: uuidOf(m.VFolderID), MountDestination: m.Destination, Subpath: m.Subpath,
			Permission: gen.VFolderMountPermission(upper(deployment.MountPermissionName(m.Permission))), DefinitionPath: m.DefinitionPath,
		},
		ResourceSlots: make([]*gen.ResourceSlotQuantity, 0, len(v.Slots)), Mounts: make([]*gen.DeploymentRevisionMount, 0, len(v.Mounts)),
		PresetValues: make([]*gen.DeploymentRevisionPresetValue, 0, len(v.PresetValues)),
		RecipeSource: v.Recipe, RecipeChangedFields: recipeapi.ChangedFields(v.Recipe),
	}
	if d := v.DeploymentRevisionID; d != nil {
		u := d.UUID()
		out.DeploymentRevisionID = &u
	}
	for _, s := range v.Slots {
		out.ResourceSlots = append(out.ResourceSlots, &gen.ResourceSlotQuantity{SlotName: s.SlotName, Quantity: scalar.Decimal(s.Quantity)})
	}
	for _, x := range v.Mounts {
		out.Mounts = append(out.Mounts, &gen.DeploymentRevisionMount{
			VfolderID: uuidOf(x.VFolderID), MountDestination: x.Destination,
			MountPermission: gen.VFolderMountPermission(upper(deployment.MountPermissionName(x.Permission))), Subpath: x.Subpath,
		})
	}
	for _, p := range v.PresetValues {
		out.PresetValues = append(out.PresetValues, &gen.DeploymentRevisionPresetValue{
			RuntimeVariantPresetID: uuidOf(p.RuntimeVariantPresetID), PresetTarget: gen.PresetTarget(upper(p.PresetTarget)),
			ValueType: gen.PresetValueType(upper(p.ValueType)), Key: p.Key, Value: p.Value,
		})
	}
	return out
}

// modelRecipeRequest is the error of recipe inputs that cannot be read in a request of a model
// deployment.
func modelRecipeRequest(op errcode.Operation) recipeapi.Request {
	return recipeapi.Request{Type: modeldeployment.Kind{}.Type(), Op: op}
}

// modelCreateInput converts the input of a create through the input of a deployment: the
// fields they share mean the same.
func modelCreateInput(in gen.CreateModelDeploymentInput, written writtenValue) (deployment.CreateInput, error) {
	out := gen.CreateDeploymentInput{
		ProjectID: in.ProjectID, ResourceGroupID: in.ResourceGroupID, Name: in.Name, Tags: in.Tags, OpenToPublic: in.OpenToPublic,
		RoutePort: in.RoutePort, ReplicaCount: in.ReplicaCount, Strategy: in.Strategy, StrategySettings: in.StrategySettings,
		RevisionHistoryLimit: in.RevisionHistoryLimit, AgentIds: in.AgentIds, Recipe: in.Recipe,
	}
	if r := in.InitialRevision; r != nil {
		out.InitialRevision = &gen.InitialDeploymentRevisionInput{
			RevisionPresetID: r.RevisionPresetID, RuntimeVariantID: r.RuntimeVariantID, ImageID: r.ImageID, ClusterMode: r.ClusterMode,
			ClusterSize: r.ClusterSize, DeviceModelID: r.DeviceModelID, ResourceSlots: r.ResourceSlots, ResourceOpts: r.ResourceOpts, Environ: r.Environ,
			PresetValues: r.PresetValues, ModelMountConfig: r.ModelMountConfig, ModelDefinition: r.ModelDefinition, Mounts: r.Mounts,
		}
	}
	return deploymentCreateInput(out, written, modelRecipeRequest(errcode.Create))
}

func (r *Resolver) modelDeploymentNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, modelDeploymentID, r.Deployments.BulkGetModel,
		func(m deployment.ModelDeployment) modeldeployment.ModelDeploymentID { return m.ID },
		func(m deployment.ModelDeployment) gen.Node { return modelDeploymentNode(m) })
}

func (r *Resolver) modelRevisionNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	return loadRows(ctx, keys, modelRevisionID, r.Deployments.BulkGetModelRevision,
		func(v deployment.ModelRevision) deployment.ModelRevisionID { return v.ID },
		func(v deployment.ModelRevision) gen.Node { return modelRevisionNode(v) })
}

// addModelRevisionInput converts the input of a new model revision through the input of a
// deployment revision: the fields they share mean the same.
func addModelRevisionInput(id uuid.UUID, in gen.AddModelRevisionInput, written writtenValue) (deployment.AddModelRevisionInput, error) {
	out := deployment.AddModelRevisionInput{ModelDeploymentID: modelDeploymentID(id)}
	rev, err := deploymentRevisionInput(errcode.Update, gen.InitialDeploymentRevisionInput{
		RevisionPresetID: in.RevisionPresetID, RuntimeVariantID: in.RuntimeVariantID, ImageID: in.ImageID, ClusterMode: in.ClusterMode,
		ClusterSize: in.ClusterSize, DeviceModelID: in.DeviceModelID, ResourceSlots: in.ResourceSlots, ResourceOpts: in.ResourceOpts, Environ: in.Environ,
		PresetValues: in.PresetValues, ModelMountConfig: in.ModelMountConfig, ModelDefinition: in.ModelDefinition, Mounts: in.Mounts,
	})
	if err != nil {
		return out, err
	}
	rev.Activate = in.Activate != nil && *in.Activate
	out.Revision = rev
	if in.Recipe != nil {
		out.RecipeDeviceModelID = idPtr[devicemodelentity.Kind](in.Recipe.DeviceModelID)
		out.Recipe, err = recipeRequest(*in.Recipe, written.field("recipe"), modelRecipeRequest(errcode.Update))
	}
	return out, err
}

// modelUpdateInput converts an update input through the one of a deployment.
func modelUpdateInput(in gen.UpdateModelDeploymentInput) (deployment.ModelUpdateInput, error) {
	d, err := deploymentUpdateInput(gen.UpdateDeploymentInput{
		Name: in.Name, Strategy: in.Strategy, StrategySettings: in.StrategySettings,
		RevisionHistoryLimit: in.RevisionHistoryLimit, DeployingTimeoutSeconds: in.DeployingTimeoutSeconds,
	})
	if err != nil {
		return deployment.ModelUpdateInput{}, err
	}
	return deployment.ModelUpdateInput{
		Name: d.Name, Strategy: d.Strategy, StrategySettings: d.StrategySettings,
		RevisionHistoryLimit: d.RevisionHistoryLimit, DeployingTimeoutSecs: d.DeployingTimeoutSecs,
	}, nil
}

func modelDeploymentPayload(res query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]) *gen.PartialBulkModelDeploymentPayload {
	out := &gen.PartialBulkModelDeploymentPayload{
		Successes: make([]*gen.ModelDeployment, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, m := range res.Successes {
		out.Successes = append(out.Successes, modelDeploymentNode(m))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}
