package recipeapi

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strings"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// The conversions between a revision request and the revision of the settings of a recipe. A
// deployment and a model deployment use the same ones.
//
// What a request writes leaves out the device model, which narrows the combination, and the
// values a recipe has no setting for: the revision preset, the callback URL and activate.

// WrittenRevision is what a revision request writes, as the first revision of the settings of
// a deployment recipe. The values of a model are not in it.
func WrittenRevision(in deployment.RevisionInput) recipe.DeploymentRevision {
	out := recipe.DeploymentRevision{
		RevisionValues: writtenValues(in), StartupCommand: in.StartupCommand, BootstrapScript: in.BootstrapScript,
		TerminationGracePeriod: in.TerminationGracePeriod,
	}
	if in.Ports != nil {
		out.Ports = make([]recipe.Port, 0, len(in.Ports))
	}
	for _, p := range in.Ports {
		out.Ports = append(out.Ports, recipe.Port{Port: p.Port, Protocol: strings.ToUpper(string(p.Protocol))})
	}
	if h := in.HealthCheck; h != nil {
		out.HealthCheck = &recipe.HealthCheck{
			Port: &h.Port, Path: h.Path, Interval: h.Interval, MaxRetries: h.MaxRetries, InitialDelay: h.InitialDelay,
			MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: h.ExpectedStatusCode,
		}
	}
	if m := in.MetricsEndpoint; m != nil {
		out.MetricsEndpoint = &recipe.MetricsEndpoint{Port: &m.Port, Path: &m.Path}
	}
	return out
}

// WrittenModelRevision is what a revision request writes, as the first revision of the
// settings of a model deployment recipe. The ports, the health check and the metrics endpoint
// of a model revision are in its model definition.
func WrittenModelRevision(in deployment.RevisionInput) recipe.ModelRevision {
	out := recipe.ModelRevision{RevisionValues: writtenValues(in), ModelDefinition: written(in.ModelDefinition)}
	if in.RuntimeVariantID != nil {
		out.RuntimeVariantID = new(recipe.NewReference(in.RuntimeVariantID.UUID()))
	}
	if in.PresetValues != nil {
		out.PresetValues = make([]recipe.PresetValue, 0, len(in.PresetValues))
	}
	for _, v := range in.PresetValues {
		out.PresetValues = append(out.PresetValues, recipe.PresetValue{
			RuntimeVariantPresetID: new(recipe.NewReference(v.RuntimeVariantPresetID.UUID())), Value: &v.Value,
		})
	}
	if m := in.ModelMount; m != nil {
		out.ModelMountConfig = &recipe.ModelMount{
			VFolderID: new(recipe.NewReference(m.VFolderID.UUID())), MountDestination: m.Destination, Subpath: m.Subpath,
			Permission: writtenPermission(m.Permission), DefinitionPath: m.DefinitionPath,
		}
	}
	return out
}

func writtenValues(in deployment.RevisionInput) recipe.RevisionValues {
	out := recipe.RevisionValues{
		ClusterSize: in.ClusterSize, ResourceOpts: written(in.ResourceOpts), Environ: written(in.Environ),
	}
	if in.ImageID != nil {
		out.ImageID = new(recipe.NewReference(in.ImageID.UUID()))
	}
	if in.ClusterMode != nil {
		mode := recipeSingle
		if *in.ClusterMode == deployment.ClusterMultiNode {
			mode = recipeMulti
		}
		out.ClusterMode = &mode
	}
	// An empty list replaces that of the recipe.
	if in.Slots != nil {
		out.ResourceSlots = make([]recipe.Slot, 0, len(in.Slots))
	}
	for _, s := range in.Slots {
		out.ResourceSlots = append(out.ResourceSlots, recipe.Slot{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	for _, m := range in.Mounts {
		out.Mounts = append(out.Mounts, recipe.Mount{
			VFolderID: new(recipe.NewReference(m.VFolderID.UUID())), Subpath: m.Subpath, MountDestination: m.Destination,
			MountPermission: writtenPermission(m.Permission),
		})
	}
	return out
}

// written is a JSON value of a request; a null writes nothing.
func written(v json.RawMessage) jsontext.Value {
	if len(v) == 0 || string(v) == "null" {
		return nil
	}
	return jsontext.Value(v)
}

func writtenPermission(p *string) *string {
	if p == nil {
		return nil
	}
	if *p == deployment.MountReadWrite {
		return new(recipeReadWrite)
	}
	return new(recipeReadOnly)
}

// RequestedDevice is the device model a revision request names: that of its recipe or that of
// the revision.
func RequestedDevice(op errcode.Operation, ofRecipe, ofRevision *devicemodelentity.DeviceModelID) (*devicemodelentity.DeviceModelID, error) {
	if ofRevision == nil {
		return ofRecipe, nil
	}
	if ofRecipe != nil && *ofRecipe != *ofRevision {
		return nil, deploymentapi.InvalidInput(op, "the request names two device models")
	}
	return ofRevision, nil
}

// StartedRevision is the revision of a settled recipe: the revision preset, the callback URL and
// activate are those of the request in, every other value that of the settled settings. The
// settings are those of a deployment or of a model deployment.
func StartedRevision(op errcode.Operation, in deployment.RevisionInput, started recipe.Started) (deployment.RevisionInput, error) {
	out := deployment.RevisionInput{PresetID: in.PresetID, CallbackURL: in.CallbackURL, Activate: in.Activate}
	switch s := started.Settings.(type) {
	case *recipe.DeploymentSettings:
		r := s.InitialRevision
		if r == nil {
			break
		}
		if err := startedValues(op, &out, r.RevisionValues); err != nil {
			return in, err
		}
		out.StartupCommand, out.BootstrapScript = r.StartupCommand, r.BootstrapScript
		out.TerminationGracePeriod = r.TerminationGracePeriod
		startedServing(&out, r)
		return out, nil
	case *recipe.ModelDeploymentSettings:
		r := s.InitialRevision
		if r == nil {
			break
		}
		if err := startedValues(op, &out, r.RevisionValues); err != nil {
			return in, err
		}
		if err := startedModel(op, &out, r); err != nil {
			return in, err
		}
		return out, nil
	}
	return in, deploymentapi.InvalidInput(op, "the recipe has no revision")
}

func startedValues(op errcode.Operation, out *deployment.RevisionInput, v recipe.RevisionValues) error {
	out.ImageID = referred[entity.ImageKind](v.ImageID)
	out.DeviceModelID = referred[devicemodelentity.Kind](v.DeviceModelID)
	out.ClusterSize = v.ClusterSize
	out.ResourceOpts, out.Environ = json.RawMessage(v.ResourceOpts), json.RawMessage(v.Environ)
	if v.ClusterMode != nil {
		mode, ok := deployment.ClusterModeOf(*v.ClusterMode)
		if !ok {
			return deploymentapi.InvalidInput(op, "clusterMode is SINGLE_NODE or MULTI_NODE")
		}
		out.ClusterMode = &mode
	}
	for _, s := range v.ResourceSlots {
		out.Slots = append(out.Slots, deployment.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	for _, m := range v.Mounts {
		folder := referred[entity.VFolderKind](m.VFolderID)
		if folder == nil {
			continue
		}
		permission, err := startedPermission(op, m.MountPermission)
		if err != nil {
			return err
		}
		out.Mounts = append(out.Mounts, deployment.MountInput{
			VFolderID: *folder, Destination: m.MountDestination, Permission: permission, Subpath: m.Subpath,
		})
	}
	return nil
}

// startedServing puts the ports, the health check and the metrics endpoint. Merge has named a
// port or a path they miss.
func startedServing(out *deployment.RevisionInput, r *recipe.DeploymentRevision) {
	for _, p := range r.Ports {
		protocol := deployment.PortProtocol(strings.ToLower(p.Protocol))
		out.Ports = append(out.Ports, deployment.Port{Port: p.Port, Protocol: protocol})
	}
	if h := r.HealthCheck; h != nil && h.Port != nil {
		out.HealthCheck = &deployment.HealthCheckInput{
			Port: *h.Port, Path: h.Path, Interval: h.Interval, MaxRetries: h.MaxRetries, InitialDelay: h.InitialDelay,
			MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: h.ExpectedStatusCode,
		}
	}
	if m := r.MetricsEndpoint; m != nil && m.Port != nil && m.Path != nil {
		out.MetricsEndpoint = &deployment.MetricsEndpoint{Port: *m.Port, Path: *m.Path}
	}
}

func startedModel(op errcode.Operation, out *deployment.RevisionInput, r *recipe.ModelRevision) error {
	out.RuntimeVariantID = referred[entity.RuntimeVariantKind](r.RuntimeVariantID)
	out.ModelDefinition = json.RawMessage(r.ModelDefinition)
	for _, v := range r.PresetValues {
		// A value only an input would fill is missing from a settled revision.
		id := referred[entity.RuntimeVariantPresetKind](v.RuntimeVariantPresetID)
		if id != nil && v.Value != nil {
			out.PresetValues = append(out.PresetValues, deployment.PresetValueInput{RuntimeVariantPresetID: *id, Value: *v.Value})
		}
	}
	m := r.ModelMountConfig
	if m == nil {
		return nil
	}
	folder := referred[entity.VFolderKind](m.VFolderID)
	if folder == nil {
		return nil
	}
	permission, err := startedPermission(op, m.Permission)
	out.ModelMount = &deployment.ModelMountInput{
		VFolderID: *folder, Destination: m.MountDestination, Subpath: m.Subpath, Permission: permission,
		DefinitionPath: m.DefinitionPath,
	}
	return err
}

func startedPermission(op errcode.Operation, p *string) (*string, error) {
	if p == nil {
		return nil, nil
	}
	return deploymentapi.MountPermission(op, *p)
}

// referred is the id a settled reference names, nil for none: a settled recipe holds no
// deleted reference.
func referred[K entity.Kind](r *recipe.Reference) *entity.ID[K] {
	if r == nil {
		return nil
	}
	id, ok := r.ID()
	if !ok {
		return nil
	}
	return new(entity.NewID[K](id))
}
