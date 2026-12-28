package modeldeploymentsrest

import (
	"context"
	"encoding/json"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func response(m deployment.ModelDeployment) gen.ModelDeployment {
	id := m.ID.UUID()
	out := gen.ModelDeployment{Id: id, DeploymentId: &id, CreatedAt: m.CreatedAt}
	if c := m.CurrentRevisionID; c != nil {
		u := c.UUID()
		out.CurrentRevisionId = &u
	}
	return out
}

// revisionResponses converts model revisions with one read of the recipes they started from.
func (h *Handler) revisionResponses(ctx context.Context, vs []deployment.ModelRevision) ([]gen.ModelRevision, error) {
	sources := make([]recipeentity.Source, len(vs))
	for i, v := range vs {
		sources[i] = v.Recipe
	}
	refs, err := recipeapi.ReadRefs(ctx, h.recipes, sources)
	if err != nil {
		return nil, err
	}
	out := make([]gen.ModelRevision, len(vs))
	for i, v := range vs {
		out[i] = revisionResponse(v)
		ref := refs.Of(v.Recipe)
		out[i].RecipeId, out[i].RecipeRevisionId, out[i].RecipeConfigurationId = ref.RecipeID, ref.RevisionID, ref.ConfigurationID
	}
	return out, nil
}

func revisionResponse(v deployment.ModelRevision) gen.ModelRevision {
	m := v.ModelMount
	out := gen.ModelRevision{
		Id: v.ID.UUID(), ModelDeploymentId: v.ModelDeploymentID.UUID(), RevisionNumber: int(v.RevisionNumber),
		ClusterMode: gen.ClusterMode(deployment.ClusterModeName(v.ClusterMode)), ClusterSize: int(v.ClusterSize), CudaDevices: int(v.CudaDevices),
		ResourceOpts: jsonValue(v.ResourceOpts), Environ: jsonValue(v.Environ), ImageId: idPtr(v.ImageID),
		RuntimeVariantId: idPtr(v.RuntimeVariantID), RevisionPresetId: idPtr(v.RevisionPresetID), DeviceModelId: idPtr(v.DeviceModelID), CreatedAt: v.CreatedAt,
		RecipeChangedFields: recipeapi.ChangedFields(v.Recipe),
		ModelMountConfig: gen.ModelMountConfig{
			MountDestination: m.Destination, Subpath: m.Subpath, DefinitionPath: m.DefinitionPath,
			Permission: gen.VFolderMountPermission(deployment.MountPermissionName(m.Permission)), VfolderId: idPtr(m.VFolderID),
		},
		ResourceSlots: make([]gen.ResourceSlotQuantity, 0, len(v.Slots)), Mounts: make([]gen.DeploymentRevisionMount, 0, len(v.Mounts)),
		PresetValues: make([]gen.DeploymentRevisionPresetValue, 0, len(v.PresetValues)),
	}
	if d := v.DeploymentRevisionID; d != nil {
		u := d.UUID()
		out.DeploymentRevisionId = &u
	}
	if len(v.ModelDefinitionOverride) > 0 {
		var def gen.JSON = v.ModelDefinitionOverride
		out.ModelDefinitionOverride = &def
	}
	for _, s := range v.Slots {
		out.ResourceSlots = append(out.ResourceSlots, gen.ResourceSlotQuantity{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	for _, x := range v.Mounts {
		out.Mounts = append(out.Mounts, gen.DeploymentRevisionMount{
			MountDestination: x.Destination, MountPermission: gen.VFolderMountPermission(deployment.MountPermissionName(x.Permission)),
			Subpath: x.Subpath, VfolderId: idPtr(x.VFolderID),
		})
	}
	for _, p := range v.PresetValues {
		out.PresetValues = append(out.PresetValues, gen.DeploymentRevisionPresetValue{
			Key: p.Key, PresetTarget: gen.PresetTarget(p.PresetTarget), Value: p.Value, ValueType: gen.PresetValueType(p.ValueType),
			RuntimeVariantPresetId: idPtr(p.RuntimeVariantPresetID),
		})
	}
	return out
}

func bulkResponse(res query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]) gen.PartialBulkModelDeploymentPayload {
	out := gen.PartialBulkModelDeploymentPayload{
		Successes: make([]gen.ModelDeployment, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, m := range res.Successes {
		out.Successes = append(out.Successes, response(m))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: deploymentapi.FailureMessage(f.Err)})
	}
	return out
}

func jsonValue(raw json.RawMessage) gen.JSON {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

// idPtr is the uuid of an optional id.
func idPtr[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	u := id.UUID()
	return &u
}
