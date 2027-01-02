package deploymentstore

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/vfoldermount"
)

// revisionValues are the values of a new revision after the preset and the defaults filled
// what the request left out.
type revisionValues struct {
	preset   *entity.DeploymentPresetID
	variant  *entity.RuntimeVariantID
	image    entity.ImageID
	mode     deployment.ClusterMode
	size     int32
	opts     []byte
	environ  []byte
	override []byte
	// definitions are the model definitions of the preset and the request, from the lowest
	// priority, which override merges.
	definitions []json.RawMessage
	startup     *string
	bootstrap   *string
	slots       []deployment.SlotQuantity
	cudaDevices int32
	presets     []deployment.PresetValue
	defaults    presetDefaults
	hasPreset   bool
	termination float64
	deviceModel *devicemodelentity.DeviceModelID
}

// presetDefaults are the deployment values a preset sets.
type presetDefaults struct {
	replicaCount int32
	// frontends is nil when the preset specifies no ingress frontend and empty for none.
	frontends            []deployment.ComponentFrontend
	revisionHistoryLimit *int32
	strategy             string
	strategySettings     []byte
}

// presetImages are the images of the revision presets of a request that names no image, read
// before its transaction: the request needs their READ, and resolveRevision takes no other
// image from a preset.
type presetImages map[entity.DeploymentPresetID]entity.ImageID

// presetImages reads the preset images of revisions in one statement. A preset that does not
// exist has none; resolveRevision refuses the request.
func (s *Store) presetImages(ctx context.Context, op errcode.Operation, revisions ...deployment.RevisionInput) (presetImages, error) {
	var ids []uuid.UUID
	for _, in := range revisions {
		if in.ImageID == nil && in.PresetID != nil {
			ids = append(ids, in.PresetID.UUID())
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := pipeline.ReadPublic(ctx, s.std.Pipeline, presetImagesRead{q: s.q, ids: ids})
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), op)
	}
	out := make(presetImages, len(rows))
	for _, r := range rows {
		out[r.ID] = r.ImageID
	}
	return out, nil
}

// presetImagesRead reads the images of revision presets before the operation, to name the
// references the gate decides.
type presetImagesRead struct {
	q   *sqlgen.Queries
	ids []uuid.UUID
}

func (presetImagesRead) Operation() rbac.Operation { return deployment.GetOperation().Operation }

func (presetImagesRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r presetImagesRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.ListRevisionPresetImagesRow, error) {
	return r.q.ListRevisionPresetImages(ctx, tx, r.ids)
}

// revisionReferences are the READ of the image and of each folder a revision request names,
// or of the image of its preset when it names no image, and the UPDATE of each folder it mounts
// read write.
func revisionReferences(op errcode.Operation, in deployment.RevisionInput, images presetImages) []rbac.Requirement {
	var refs []rbac.Requirement
	image := in.ImageID
	if image == nil && in.PresetID != nil {
		if id, ok := images[*in.PresetID]; ok {
			image = &id
		}
	}
	if image != nil {
		refs = append(refs, rbac.SingleRequirement{Op: deployment.ReadImageOperation(op), ID: image.Runtime()})
	}
	read, update := map[entity.VFolderID]bool{}, map[entity.VFolderID]bool{}
	for _, m := range folderMounts(in) {
		if !read[m.id] {
			read[m.id] = true
			refs = append(refs, rbac.SingleRequirement{Op: deployment.ReadVFolderOperation(op), ID: m.id.Runtime()})
		}
		if m.permission == vfolder.MountReadWrite && !update[m.id] {
			update[m.id] = true
			refs = append(refs, rbac.SingleRequirement{Op: deployment.UpdateVFolderOperation(op), ID: m.id.Runtime()})
		}
	}
	return refs
}

// folderMount is a folder a revision request mounts, with the permission it asks.
type folderMount struct {
	id         entity.VFolderID
	permission vfolder.MountPermission
}

// folderMounts are the model folder and the mounted folders of a request.
func folderMounts(in deployment.RevisionInput) []folderMount {
	out := make([]folderMount, 0, len(in.Mounts)+1)
	add := func(id entity.VFolderID, permission *string) {
		out = append(out, folderMount{id: id, permission: vfolder.RequestedMountPermission(permission)})
	}
	if in.ModelMount != nil {
		add(in.ModelMount.VFolderID, in.ModelMount.Permission)
	}
	for _, m := range in.Mounts {
		add(m.VFolderID, m.Permission)
	}
	return out
}

// revisionRequest is a revision request and the preset images its references were decided on.
type revisionRequest struct {
	op     errcode.Operation
	in     deployment.RevisionInput
	images presetImages
	// group is the resource group of the deployment.
	group entity.ResourceGroupID
}

// resolveRevision fills the values a request leaves out from its preset, then from the
// defaults, and checks them against the tables the revision refers to. A preset image other
// than the one of images is a conflict.
func (s *Store) resolveRevision(ctx context.Context, tx pgx.Tx, req revisionRequest) (revisionValues, error) {
	typ, op, in := deployment.Type(), req.op, req.in
	v := revisionValues{mode: deployment.ClusterSingleNode, size: 1, opts: []byte("{}"), environ: []byte("{}"), termination: deployment.DefaultTerminationGracePeriod}
	invalid := func(msg string) error { return errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg(msg) }
	var variant *entity.RuntimeVariantID
	var image *entity.ImageID
	preset := presetSlots{types: map[string]entity.ResourceSlotTypeID{}}
	values := map[entity.RuntimeVariantPresetID]string{}
	if in.PresetID != nil {
		// Before any group lock, the order an update of the preset takes them.
		if err := s.q.LockRevisionPreset(ctx, tx, *in.PresetID); err != nil {
			return v, db.TranslateError(err, typ, op)
		}
		p, found, err := db.Optional(s.q.GetRevisionPreset(ctx, tx, *in.PresetID))
		switch {
		case err != nil:
			return v, db.TranslateError(err, typ, op)
		case !found:
			return v, invalid("the revision preset does not exist")
		case in.ImageID == nil && req.images[*in.PresetID] != p.ImageID:
			return v, deployment.Conflict(op, "the image of the revision preset changed: send the request again")
		}
		v.preset, v.hasPreset = in.PresetID, true
		variant, image = &p.RuntimeVariantID, &p.ImageID
		v.mode, v.size = deployment.ClusterMode(p.ClusterMode), p.ClusterSize
		v.opts, v.environ = p.ResourceOpts, p.Environ
		v.startup, v.bootstrap = textPtr(p.StartupCommand), textPtr(p.BootstrapScript)
		if len(p.ModelDefinition) > 0 {
			v.definitions = append(v.definitions, p.ModelDefinition)
		}
		v.defaults = presetDefaults{replicaCount: p.ReplicaCount, strategy: p.Strategy, strategySettings: p.StrategySettings}
		if p.IngressFrontendsSpecified {
			if v.defaults.frontends, err = s.presetIngressFrontends(ctx, tx, *in.PresetID, op); err != nil {
				return v, err
			}
		}
		if p.RevisionHistoryLimit.Valid {
			v.defaults.revisionHistoryLimit = &p.RevisionHistoryLimit.Int32
		}
		slots, err := s.q.ListRevisionPresetSlots(ctx, tx, *in.PresetID)
		if err != nil {
			return v, db.TranslateError(err, typ, op)
		}
		for _, sl := range slots {
			preset.types[sl.SlotName] = sl.ResourceSlotTypeID
			preset.slots = append(preset.slots, deployment.SlotInput{SlotName: sl.SlotName, Quantity: sl.Quantity})
		}
		vals, err := s.q.ListRevisionPresetValues(ctx, tx, *in.PresetID)
		if err != nil {
			return v, db.TranslateError(err, typ, op)
		}
		for _, pv := range vals {
			values[pv.RuntimeVariantPresetID] = pv.Value
		}
	}
	if in.RuntimeVariantID != nil {
		variant = in.RuntimeVariantID
	}
	if in.NamesModel() {
		if variant == nil {
			return v, invalid("runtimeVariantId is needed for a model when there is no revision preset")
		}
		if in.ModelMount == nil {
			return v, invalid("modelMountConfig is needed for a model")
		}
	}
	v.variant = variant
	if in.ImageID != nil {
		image = in.ImageID
	}
	if image == nil {
		return v, invalid("imageId is needed when there is no revision preset")
	}
	v.image = *image
	if in.ClusterMode != nil {
		v.mode = *in.ClusterMode
	}
	if in.ClusterSize != nil {
		v.size = *in.ClusterSize
	}
	if err := s.checkReplicaContainers(ctx, tx, req.op, groupReplica{group: req.group, size: v.size}); err != nil {
		return v, err
	}
	var err error
	if v.opts, err = mergeObjects(v.opts, in.ResourceOpts); err != nil {
		return v, invalid("resourceOpts is a JSON object")
	}
	if err := deployment.CheckResourceOpts(op, v.opts); err != nil {
		return v, err
	}
	if v.environ, err = mergeObjects(v.environ, in.Environ); err != nil {
		return v, invalid("environ is a JSON object")
	}
	if err := deployment.CheckEnvironNames(op, v.environ); err != nil {
		return v, err
	}
	if in.HasModelDefinition() {
		v.definitions = append(v.definitions, in.ModelDefinition)
	}
	layers := make([][]byte, len(v.definitions))
	for i, d := range v.definitions {
		layers[i] = d
	}
	if v.override, err = deployment.MergeModelDefinitions(layers...); err != nil {
		return v, invalid("modelDefinition is a JSON object")
	}
	if in.StartupCommand != nil {
		v.startup = in.StartupCommand
	}
	if in.BootstrapScript != nil {
		v.bootstrap = in.BootstrapScript
	}
	if in.TerminationGracePeriod != nil {
		v.termination = *in.TerminationGracePeriod
	}
	if v.variant != nil {
		if ok, err := s.q.RuntimeVariantExists(ctx, tx, *v.variant); err != nil {
			return v, db.TranslateError(err, typ, op)
		} else if !ok {
			return v, invalid("the runtime variant does not exist")
		}
	}
	if ok, err := s.q.ImageExists(ctx, tx, v.image); err != nil {
		return v, db.TranslateError(err, typ, op)
	} else if !ok {
		return v, invalid("the image does not exist or is not ready")
	}
	gpu, err := s.convertGPUSlots(ctx, tx, req, preset.slots)
	if err != nil {
		return v, err
	}
	if err := s.checkRequestedGPU(ctx, tx, op, in.Slots); err != nil {
		return v, err
	}
	v.cudaDevices = gpu.Devices
	if v.slots, err = s.resolveSlots(ctx, tx, op, slotRequest{
		merged: gpu.Slots, preset: preset, request: in.Slots, devices: gpu.Devices,
	}); err != nil {
		return v, err
	}
	v.deviceModel = in.DeviceModelID
	if err := s.checkDeviceModel(ctx, tx, op, v); err != nil {
		return v, err
	}
	if v.variant != nil {
		if v.presets, err = s.resolvePresetValues(ctx, tx, op, presetRequest{variant: *v.variant, fromPreset: values, in: in.PresetValues}); err != nil {
			return v, err
		}
	}
	return v, nil
}

// groupReplica is a replica of size containers in the resource group group.
type groupReplica struct {
	group entity.ResourceGroupID
	size  int32
}

// checkReplicaContainers checks the containers of a replica against what the execution
// environment of the resource group is recorded to do.
func (s *Store) checkReplicaContainers(ctx context.Context, tx pgx.Tx, op errcode.Operation, r groupReplica) error {
	rows, err := s.q.ResourceGroupCapabilities(ctx, tx, r.group)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	for _, raw := range rows {
		var c executionenvironment.Capabilities
		if err := json.Unmarshal(raw, &c); err != nil {
			return fmt.Errorf("read the capabilities of the execution environment: %w", err)
		}
		if err := deployment.CheckReplicaContainers(op, r.size, c.OneContainerReplicas()); err != nil {
			return err
		}
	}
	return nil
}

// checkDeviceModel checks the device model of a revision against its slots and locks its row,
// so that a merge or a purge of it waits for the transaction.
func (s *Store) checkDeviceModel(ctx context.Context, tx pgx.Tx, op errcode.Operation, v revisionValues) error {
	gpu := deployment.GPURequest{Slots: v.slots, Devices: v.cudaDevices}
	if err := deployment.CheckDeviceModelRequest(op, v.deviceModel, gpu); err != nil || v.deviceModel == nil {
		return err
	}
	found, err := s.q.LockDeviceModel(ctx, tx, *v.deviceModel)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	return deployment.CheckDeviceModelExists(op, len(found) > 0)
}

// presetSlots are the slots of a revision preset and their slot types by name.
type presetSlots struct {
	slots []deployment.SlotInput
	types map[string]entity.ResourceSlotTypeID
}

// slotRequest is the slots of a revision after the preset filled the request, with the slot types
// of the preset and the slots of the request.
type slotRequest struct {
	merged  []deployment.SlotInput
	preset  presetSlots
	request []deployment.SlotInput
	// devices are the whole GPU devices of the merged slots.
	devices int32
}

// presetRequest is the preset values of a revision and the values of a request, of one runtime
// variant.
type presetRequest struct {
	variant    entity.RuntimeVariantID
	fromPreset map[entity.RuntimeVariantPresetID]string
	in         []deployment.PresetValueInput
}

// newRevision is a revision to write: the deployment and its resource group, the request and
// the values after the preset and the defaults.
type newRevision struct {
	dep entity.DeploymentID
	// name is the name of the deployment; set for the revision of a model deployment.
	name  string
	group entity.ResourceGroupID
	in    deployment.RevisionInput
	v     revisionValues
	// file is set for the revision of a model deployment.
	file deployment.ModelFile
	// started is the recipe the revision was settled from, nil for none.
	started *recipeentity.Start
	// content is set by completeRevision.
	content *deployment.RevisionContent
}

// convertGPUSlots fills the request from the preset slots and converts the GPU input
// (deployment.ConvertRevisionSlots) by the share memory of the resource group.
func (s *Store) convertGPUSlots(ctx context.Context, tx pgx.Tx, req revisionRequest, preset []deployment.SlotInput) (resourceopts.GPUInput, error) {
	typ, op := deployment.Type(), req.op
	unit := resourceopts.DefaultCudaShareUnitMemory
	set, found, err := db.Optional(s.q.GetResourceGroupCudaShareUnit(ctx, tx, req.group))
	if err != nil {
		return resourceopts.GPUInput{}, db.TranslateError(err, typ, op)
	}
	if found && set.Valid {
		unit = set.Int64
	}
	return deployment.ConvertRevisionSlots(op, deployment.SlotLayers{Preset: preset, Request: req.in.Slots}, unit)
}

// checkRequestedGPU refuses a GPU of 0 the request writes where cuda.mem is required: beside
// another slot the conversion leaves no trace of it (deployment.RequestedGPU).
func (s *Store) checkRequestedGPU(ctx context.Context, tx pgx.Tx, op errcode.Operation, request []deployment.SlotInput) error {
	typ := deployment.Type()
	required, err := s.q.ListRequiredSlotNames(ctx, tx)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	if why := resourceopts.RequiredSlotRefusal(required, deployment.RequestedGPU(request), 0); why != "" {
		return errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg(why)
	}
	return nil
}

// resolveSlots finds the slot type of each slot. A slot of the preset keeps its type, also a
// disabled one; a slot the request names and a slot the conversion made need an enabled type.
func (s *Store) resolveSlots(ctx context.Context, tx pgx.Tx, op errcode.Operation, req slotRequest) ([]deployment.SlotQuantity, error) {
	typ := deployment.Type()
	named := make(map[string]bool, len(req.request))
	for _, sl := range req.request {
		named[sl.SlotName] = true
	}
	// cuda.mem the conversion made is not the slot of the preset.
	converted := slices.ContainsFunc(req.request, func(s deployment.SlotInput) bool { return resourceopts.IsGPUSlot(s.SlotName) })
	idOf := make(map[string]entity.ResourceSlotTypeID, len(req.merged))
	var names []string
	for _, sl := range req.merged {
		if id, ok := req.preset.types[sl.SlotName]; ok && !named[sl.SlotName] && (!converted || sl.SlotName != resourceopts.SlotCudaMem) {
			idOf[sl.SlotName] = id
			continue
		}
		names = append(names, sl.SlotName)
	}
	known, err := s.q.ListResourceSlotTypesByName(ctx, tx, names)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	for _, k := range known {
		idOf[k.SlotName] = k.ID
	}
	byType := map[entity.ResourceSlotTypeID]string{}
	for _, sl := range req.merged {
		id, ok := idOf[sl.SlotName]
		if !ok {
			return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg(fmt.Sprintf("%q is not a resource slot", sl.SlotName))
		}
		byType[id] = sl.Quantity
	}
	ids := make([]uuid.UUID, 0, len(byType))
	for id := range byType {
		ids = append(ids, id.UUID())
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	rows, err := s.q.ListResourceSlotTypesByID(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	nameOf := make(map[entity.ResourceSlotTypeID]string, len(rows))
	var required []string
	for _, r := range rows {
		nameOf[r.ID] = r.SlotName
		if r.Required {
			required = append(required, r.SlotName)
		}
	}
	out := make([]deployment.SlotQuantity, 0, len(ids))
	asked := make([]resourceopts.Slot, 0, len(ids))
	for _, raw := range ids {
		id := entity.NewID[entity.ResourceSlotTypeKind](raw)
		asked = append(asked, resourceopts.Slot{SlotName: nameOf[id], Quantity: byType[id]})
		out = append(out, deployment.SlotQuantity{TypeID: id, SlotName: nameOf[id], Quantity: byType[id]})
	}
	if why := resourceopts.RequiredSlotRefusal(required, asked, req.devices); why != "" {
		return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg(why)
	}
	return out, nil
}

// resolvePresetValues merges the values of the preset with those of the request and reads the
// target, the type and the key of each runtime variant preset. A runtime variant preset of
// another variant is invalid.
func (s *Store) resolvePresetValues(ctx context.Context, tx pgx.Tx, op errcode.Operation, req presetRequest) ([]deployment.PresetValue, error) {
	typ, variant, fromPreset, in := deployment.Type(), req.variant, req.fromPreset, req.in
	merged := map[entity.RuntimeVariantPresetID]string{}
	for k, v := range fromPreset {
		merged[k] = v
	}
	for _, v := range in {
		merged[v.RuntimeVariantPresetID] = v.Value
	}
	if len(merged) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(merged))
	for id := range merged {
		ids = append(ids, id.UUID())
	}
	rows, err := s.q.ListRuntimeVariantPresetsOf(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	if len(rows) != len(ids) {
		return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("a runtime variant preset of presetValues does not exist")
	}
	out := make([]deployment.PresetValue, 0, len(rows))
	for _, r := range rows {
		if r.RuntimeVariantID != variant {
			return nil, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("a runtime variant preset of presetValues belongs to another runtime variant")
		}
		id := r.ID
		out = append(out, deployment.PresetValue{RuntimeVariantPresetID: &id, PresetTarget: r.PresetTarget, ValueType: r.ValueType, Key: r.Key, Value: merged[r.ID]})
	}
	return out, nil
}

// revisionParams is the row of a revision, without its number.
func revisionParams(nr newRevision) sqlgen.CreateRevisionParams {
	in, v := nr.in, nr.v
	params := sqlgen.CreateRevisionParams{
		DeploymentID: nr.dep, ImageID: &v.image, ResourceGroupID: &nr.group,
		ClusterMode: string(v.mode), ClusterSize: v.size, ResourceOpts: v.opts,
		Environ: v.environ, StartupCommand: text(v.startup), BootstrapScript: text(v.bootstrap),
		CallbackUrl: text(in.CallbackURL), TerminationGracePeriod: v.termination, DeviceModelID: v.deviceModel,
		RecipeChangedFields: []string{}, CudaDevices: v.cudaDevices,
	}
	if st := nr.started; st != nil {
		params.RecipeRevisionID, params.RecipeConfigurationID = st.Source.RevisionID, st.Source.ConfigurationID
		params.RecipeChangedFields = append(params.RecipeChangedFields, st.Source.ChangedFields...)
	}
	if in.HealthCheck != nil {
		h := in.HealthCheck.Resolve()
		params.HealthCheckPort, params.HealthCheckPath = int4(h.Port), text(&h.Path)
		params.HealthCheckInterval, params.HealthCheckMaxRetries = float8(h.Interval), int4(h.MaxRetries)
		params.HealthCheckInitialDelay, params.HealthCheckMaxWaitTime = float8(h.InitialDelay), float8(h.MaxWaitTime)
		params.HealthCheckExpectedStatusCode = int4(h.ExpectedStatusCode)
	}
	if m := in.MetricsEndpoint; m != nil {
		params.MetricsPort, params.MetricsPath = int4(m.Port), text(&m.Path)
	}
	return params
}

// insertRevision writes the revision row with its slots, mounts and ports. It writes no model
// column: a model revision holds those. The caller
// holds the lock of the deployment, which gives the revision number.
func (s *Store) insertRevision(ctx context.Context, tx pgx.Tx, op errcode.Operation, nr newRevision) (uuid.UUID, error) {
	typ, in, v := deployment.Type(), nr.in, nr.v
	num, err := s.q.NextRevisionNumber(ctx, tx, nr.dep)
	if err != nil {
		return uuid.Nil, db.TranslateError(err, typ, op)
	}
	if err := s.checkFolders(ctx, tx, op, in); err != nil {
		return uuid.Nil, err
	}
	params := revisionParams(nr)
	params.RevisionNumber = num
	if err := setContent(&params, nr.content); err != nil {
		return uuid.Nil, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("the revision cannot be stored")
	}
	id, err := s.q.CreateRevision(ctx, tx, params)
	if err != nil {
		return uuid.Nil, db.TranslateError(err, typ, op)
	}
	for i, port := range in.Ports {
		if err := s.q.InsertRevisionPort(ctx, tx, sqlgen.InsertRevisionPortParams{
			RevisionID: id, Position: int32(i), Port: port.Port, Protocol: string(port.Protocol),
		}); err != nil {
			return uuid.Nil, db.TranslateError(err, typ, op)
		}
	}
	for _, sl := range v.slots {
		q, err := slotNumeric(typ, op, sl.Quantity)
		if err != nil {
			return uuid.Nil, err
		}
		if err := s.q.InsertRevisionSlots(ctx, tx, sqlgen.InsertRevisionSlotsParams{RevisionID: id, ResourceSlotTypeID: sl.TypeID, Quantity: q}); err != nil {
			return uuid.Nil, db.TranslateError(err, typ, op)
		}
	}
	for _, m := range in.Mounts {
		f := m.VFolderID
		if err := s.q.InsertRevisionMounts(ctx, tx, sqlgen.InsertRevisionMountsParams{
			RevisionID: id, VfolderID: &f, MountDestination: text(m.Destination), MountPermission: mountPermission(m.Permission), Subpath: text(m.Subpath),
		}); err != nil {
			return uuid.Nil, db.TranslateError(err, typ, op)
		}
	}
	return id, nil
}

func setContent(p *sqlgen.CreateRevisionParams, content *deployment.RevisionContent) error {
	c, err := columnsOf(content)
	if err != nil {
		return err
	}
	p.ContentComplete, p.UseSudo, p.SupplementaryGids, p.InterpolationDelimiters = c.complete, c.useSudo, c.gids, c.interpolation
	p.ImageCommand, p.ImageServicePorts = c.imageCommand, c.servicePorts
	if c.uid != nil {
		p.ContainerUid = int4(*c.uid)
	}
	if c.mainGID != nil {
		p.ContainerMainGid = int4(*c.mainGID)
	}
	return nil
}

// mountPermission is the permission a mount of a revision is stored with; checkFolders
// refuses a mount it would not be stored for.
func mountPermission(p *string) string { return string(vfolder.RequestedMountPermission(p)) }

// checkFolders checks that each folder the request mounts exists and is ready, and that the
// acting user may mount it with the permission it asks (vfolder.CheckMount). The gate has
// decided the READ of each folder before.
func (s *Store) checkFolders(ctx context.Context, tx pgx.Tx, op errcode.Operation, in deployment.RevisionInput) error {
	mounts := folderMounts(in)
	want := map[entity.VFolderID]bool{}
	for _, m := range mounts {
		want[m.id] = true
	}
	ids := make([]uuid.UUID, 0, len(want))
	folders := make([]entity.VFolderID, 0, len(want))
	for id := range want {
		ids, folders = append(ids, id.UUID()), append(folders, id)
	}
	got, err := s.q.VFoldersExist(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	if len(got) != len(ids) {
		return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg("a folder of the revision does not exist or is not ready")
	}
	if len(mounts) == 0 {
		return nil
	}
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return errcode.NewEntity(deployment.Type(), op, errcode.Unauthorized).WithMsg("no acting user")
	}
	rows, err := s.mounts.Access(ctx, tx, user.ID, folders)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	for _, m := range mounts {
		if err := vfolder.CheckMount(op, m.id, m.permission, mountAccess(rows[m.id])); err != nil {
			return err
		}
	}
	return nil
}

// mountAccess is the access of a user whose READ of the vfolder the gate has passed.
func mountAccess(a vfoldermount.Access) vfolder.MountAccess {
	out := vfolder.MountAccess{
		Readable: true, PersonalOwner: a.PersonalOwner, Default: vfolder.MountPermission(a.DefaultPermission), StorageAllowed: a.StorageAllowed,
	}
	if a.Policy != nil {
		policy := vfolder.MountPermission(*a.Policy)
		out.Policy = &policy
	}
	return out
}

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func int4(v int32) pgtype.Int4 { return pgtype.Int4{Int32: v, Valid: true} }

func float8(v float64) pgtype.Float8 { return pgtype.Float8{Float64: v, Valid: true} }

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

// mergeObjects returns the JSON object base with the keys of over on it.
func mergeObjects(base []byte, over json.RawMessage) ([]byte, error) {
	out := map[string]json.RawMessage{}
	if len(base) > 0 {
		if err := json.Unmarshal(base, &out); err != nil {
			return nil, err
		}
	}
	if len(over) > 0 && string(over) != "null" {
		var o map[string]json.RawMessage
		if err := json.Unmarshal(over, &o); err != nil || o == nil {
			return nil, fmt.Errorf("not an object")
		}
		for k, v := range o {
			out[k] = v
		}
	}
	return json.Marshal(out)
}

// recipeReferences is the READ of the recipe a revision starts from, none for no recipe.
func recipeReferences(op errcode.Operation, st *recipeentity.Start) []rbac.Requirement {
	if st == nil {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{Op: deployment.ReadRecipeOperation(op), ID: st.RecipeID.Runtime()}}
}

// presetIngressFrontends is the ingress frontends a preset specifies, a list that is not nil.
func (s *Store) presetIngressFrontends(ctx context.Context, tx pgx.Tx, id entity.DeploymentPresetID, op errcode.Operation) ([]deployment.ComponentFrontend, error) {
	rows, err := s.q.ListRevisionPresetIngressFrontends(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), op)
	}
	out := make([]deployment.ComponentFrontend, len(rows))
	for i, r := range rows {
		out[i] = deployment.ComponentFrontend{GroupID: r.IngressGatewayGroupID}
		if r.TargetPort.Valid {
			out[i].TargetPort = &r.TargetPort.Int32
		}
	}
	return out, nil
}
