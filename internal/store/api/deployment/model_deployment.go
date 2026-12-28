package deploymentstore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// CreateModel makes a model deployment and the deployment it owns in one transaction: the
// deployment as Create makes it, the model deployment of the same id with its permission graph
// node in the project, the first model revision and the deployment revision made from it. The
// gate is the CREATE of model deployments in the project, with the references of Create. file is
// the model definition file the caller read for ModelFileRequest; a runtime variant that reads
// the file and got none read is a conflict. After the commit it wakes the worker, which deploys
// the revision.
func (s *Store) CreateModel(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.ModelDeployment, error) {
	if err := in.ValidateModel(); err != nil {
		return deployment.ModelDeployment{}, err
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return deployment.ModelDeployment{}, errcode.NewEntity(modeldeployment.Kind{}.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	images, err := s.presetImages(ctx, errcode.Create, in.Revision)
	if err != nil {
		return deployment.ModelDeployment{}, err
	}
	base := createWrite{s: s, in: in, user: actor.ID, images: images}
	m, err := pipeline.Write(ctx, s.std.Pipeline, createModelWrite{base: base, file: file})
	if err != nil {
		return deployment.ModelDeployment{}, err
	}
	s.std.Wakeup.Notify(deployment.Type())
	return m, nil
}

// createModelWrite is the write of CreateModel. base holds what it shares with Create.
type createModelWrite struct {
	base createWrite
	file deployment.ModelFile
}

func (w createModelWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: deployment.CreateModelOperation(), Scopes: []entity.RuntimeID{w.base.in.ProjectID.Runtime()}}
}

func (w createModelWrite) References() []rbac.Requirement { return w.base.References() }

func (w createModelWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.ModelDeployment, error) {
	made, err := w.create(ctx, tx)
	return made.model, err
}

// createdModel is what create made: the deployment and the model deployment that owns it.
type createdModel struct {
	deployment deployment.Deployment
	model      deployment.ModelDeployment
}

// create makes the deployment and the model deployment that owns it.
func (w createModelWrite) create(ctx context.Context, tx pgx.Tx) (createdModel, error) {
	var none createdModel
	if err := w.base.in.Revision.ValidateModelRevision(errcode.Create); err != nil {
		return none, err
	}
	if err := w.base.s.lockStartRecipe(ctx, tx, errcode.Create, w.base.in.Started); err != nil {
		return none, err
	}
	owned := &ownedRevision{file: w.file}
	s, in, user := w.base.s, w.base.in, w.base.user
	d, err := row.Create(ctx, s.std.Graph, tx, createSpec{s: s, in: in, user: user, images: w.base.images, owned: owned})
	if err != nil {
		return none, err
	}
	id := entity.NewID[modeldeployment.Kind](d.ID.UUID())
	m, err := row.Create(ctx, s.std.Graph, tx, modelSpec{s: s, in: in, user: user, id: id, owned: owned})
	return createdModel{deployment: d, model: m}, err
}

func (createModelWrite) AuditTargets(m deployment.ModelDeployment) []entity.RuntimeID {
	return []entity.RuntimeID{m.ID.Runtime()}
}

// ownedRevision is what the model revision keeps of the deployment its model deployment owns:
// the values after the preset and the defaults, and the deployment revision made from them.
// createSpec.Insert fills it.
type ownedRevision struct {
	// file is the model definition file of the model folder, read before the transaction.
	file               deployment.ModelFile
	values             revisionValues
	deploymentRevision uuid.UUID
}

// modelSpec is the row.EntityCreator of a model deployment with its first model revision.
type modelSpec struct {
	s     *Store
	in    deployment.CreateInput
	user  entity.UserID
	id    modeldeployment.ModelDeploymentID
	owned *ownedRevision
}

func (c modelSpec) Insert(ctx context.Context, tx pgx.Tx) (deployment.ModelDeployment, error) {
	typ, op := modeldeployment.Kind{}.Type(), errcode.Create
	got, err := c.s.q.InsertModelDeployment(ctx, tx, c.id)
	if err != nil {
		return deployment.ModelDeployment{}, db.TranslateError(err, typ, op)
	}
	if _, err := c.s.insertModelRevision(ctx, tx, modelRevisionRow{
		op: op, id: c.id, number: 1, deploymentRevision: c.owned.deploymentRevision, in: c.in.Revision, values: c.owned.values, started: c.in.Started,
	}); err != nil {
		return deployment.ModelDeployment{}, err
	}
	return deployment.ModelDeployment{ID: got.ID, CreatedAt: got.CreatedAt.Time}, nil
}

func (modelSpec) Target(m deployment.ModelDeployment) entity.RuntimeID { return m.ID.Runtime() }

func (c modelSpec) CreatedIn(deployment.ModelDeployment) []entity.RuntimeID {
	return []entity.RuntimeID{c.in.ProjectID.Runtime(), c.user.Runtime()}
}

func (modelSpec) Preconditions() []row.Precondition { return nil }

// modelRevisionRow is a model revision to write.
type modelRevisionRow struct {
	op                 errcode.Operation
	id                 modeldeployment.ModelDeploymentID
	number             int32
	deploymentRevision uuid.UUID
	in                 deployment.RevisionInput
	values             revisionValues
	// started is the recipe the revision was settled from, nil for none.
	started *recipeentity.Start
}

// modelRevisionParams is the row of a model revision.
func modelRevisionParams(r modelRevisionRow) (sqlgen.InsertModelRevisionParams, error) {
	typ, op := modeldeployment.Kind{}.Type(), r.op
	v, mount := r.values, r.in.ModelMount
	params := sqlgen.InsertModelRevisionParams{
		ModelDeploymentID: r.id, RevisionNumber: r.number, DeploymentRevisionID: uuid.NullUUID{UUID: r.deploymentRevision, Valid: true},
		ImageID: &v.image, ClusterMode: string(v.mode), ClusterSize: v.size, ResourceOpts: v.opts, Environ: v.environ,
		ModelVfolderID: &mount.VFolderID, ModelMountDestination: deployment.DefaultModelMountDestination,
		ModelMountSubpath: text(mount.Subpath), ModelMountPermission: mountPermission(mount.Permission),
		RuntimeVariantID: v.variant, ModelDefinitionPath: text(mount.DefinitionPath), RevisionPresetID: v.preset,
		DeviceModelID: v.deviceModel, RecipeChangedFields: []string{}, CudaDevices: v.cudaDevices,
	}
	if st := r.started; st != nil {
		params.RecipeRevisionID, params.RecipeConfigurationID = st.Source.RevisionID, st.Source.ConfigurationID
		params.RecipeChangedFields = append(params.RecipeChangedFields, st.Source.ChangedFields...)
	}
	if mount.Destination != nil && *mount.Destination != "" {
		params.ModelMountDestination = *mount.Destination
	}
	definition, err := deployment.StoredDefinition(v.definitions...)
	if err != nil {
		return params, errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg("modelDefinition is an object whose models are a list of objects")
	}
	params.ModelDefinitionOverride = definition
	return params, nil
}

// insertModelRevision writes a model revision: the values after the preset filled what
// the request left out, so they stay when the preset changes or is purged. The default
// definition of the runtime variant is not in it. The startup command and the bootstrap script
// of the preset are not stored: model_revisions has no column for them.
func (s *Store) insertModelRevision(ctx context.Context, tx pgx.Tx, r modelRevisionRow) (uuid.UUID, error) {
	typ, op := modeldeployment.Kind{}.Type(), r.op
	in, v := r.in, r.values
	params, err := modelRevisionParams(r)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := s.q.InsertModelRevision(ctx, tx, params)
	if err != nil {
		return uuid.Nil, db.TranslateError(err, typ, op)
	}
	for _, sl := range v.slots {
		q, err := slotNumeric(typ, op, sl.Quantity)
		if err != nil {
			return uuid.Nil, err
		}
		if err := s.q.InsertModelRevisionSlot(ctx, tx, sqlgen.InsertModelRevisionSlotParams{RevisionID: id, ResourceSlotTypeID: sl.TypeID, Quantity: q}); err != nil {
			return uuid.Nil, db.TranslateError(err, typ, op)
		}
	}
	for _, m := range in.Mounts {
		folder := m.VFolderID
		if err := s.q.InsertModelRevisionMount(ctx, tx, sqlgen.InsertModelRevisionMountParams{
			RevisionID: id, VfolderID: &folder, MountDestination: text(m.Destination), MountPermission: mountPermission(m.Permission), Subpath: text(m.Subpath),
		}); err != nil {
			return uuid.Nil, db.TranslateError(err, typ, op)
		}
	}
	for _, pv := range v.presets {
		if err := s.q.InsertModelRevisionPresetValue(ctx, tx, sqlgen.InsertModelRevisionPresetValueParams{
			RevisionID: id, RuntimeVariantPresetID: pv.RuntimeVariantPresetID, PresetTarget: pv.PresetTarget,
			ValueType: pv.ValueType, Key: pv.Key, Value: pv.Value,
		}); err != nil {
			return uuid.Nil, db.TranslateError(err, typ, op)
		}
	}
	return id, nil
}

// serveModel turns a revision of a request into the deployment revision of a model deployment:
// the ports, the health check, the command, the bootstrap script, the environment and the
// metrics endpoint of the merged model definition, and the model folder as a mount. The
// deployment revision keeps no model column.
func (s *Store) serveModel(ctx context.Context, tx pgx.Tx, op errcode.Operation, r newRevision) (newRevision, error) {
	v, mount := r.v, r.in.ModelMount
	variant, found, err := db.Optional(s.q.GetRuntimeVariantDefinition(ctx, tx, *v.variant))
	switch {
	case err != nil:
		return r, db.TranslateError(err, deployment.Type(), op)
	case !found:
		return r, errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg("the runtime variant does not exist")
	}
	definitions := v.definitions
	noFile := ""
	if variant.ReadsVfolderConfigFiles {
		switch {
		case !r.file.Asked:
			return r, errcode.NewEntity(deployment.Type(), op, errcode.Conflict).
				WithMsg("the runtime variant or the revision preset changed while the request was read; send it again")
		case r.file.Err != nil:
			return r, r.file.Err
		}
		definitions = r.file.Between(definitions, r.in.HasModelDefinition())
		if r.file.Definition == nil {
			noFile = r.file.Absence()
		}
	}
	src := deployment.ModelSources{
		ServedName: r.dep.String(), DeploymentName: r.name, VariantName: variant.Name, NoFile: noFile,
		Definitions: append([]json.RawMessage{variant.DefaultModelDefinition}, definitions...),
		Startup:     v.startup, StartupRequested: r.in.StartupCommand != nil && *r.in.StartupCommand != "", Bootstrap: v.bootstrap, Values: v.presets, Environ: v.environ, Destination: mount.Destination,
	}
	if variant.MetricsPort.Valid {
		src.Metrics = &deployment.MetricsEndpoint{Port: variant.MetricsPort.Int32, Path: variant.MetricsPath.String}
	}
	serving, err := deployment.ServeModel(op, src)
	if err != nil {
		return r, err
	}
	folder := deployment.MountInput{VFolderID: mount.VFolderID, Destination: &serving.Destination, Permission: mount.Permission, Subpath: mount.Subpath}
	r.in.Mounts = append([]deployment.MountInput{folder}, r.in.Mounts...)
	r.in.ModelMount = nil
	r.in.Ports, r.in.HealthCheck, r.in.MetricsEndpoint = serving.Ports, serving.HealthCheck, serving.Metrics
	r.v.variant, r.v.presets, r.v.preset, r.v.override = nil, nil, nil, nil
	r.v.startup, r.v.bootstrap, r.v.environ = serving.Startup, serving.Bootstrap, serving.Environ
	return r, nil
}

// modelRows is the model_deployments table as the standard operations see it: standard.Rows,
// standard.Edit and standard.Immediate. woke is set by an update that changed a value the
// worker reads.
type modelRows struct {
	s    *Store
	woke *bool
}

func (modelRows) Type() entity.Type { return modeldeployment.Kind{}.Type() }

func (modelRows) Ops() standard.Ops {
	return standard.Ops{
		Get: deployment.GetModelOperation(), BulkGet: deployment.BulkGetModelOperation(),
		Update: deployment.UpdateModelOperation(), PartialBulkUpdate: deployment.PartialBulkUpdateModelOperation(),
		Purge: deployment.PurgeModelOperation(),
	}
}

func (modelRows) ValidateIDs(op errcode.Operation, ids []modeldeployment.ModelDeploymentID) error {
	return deployment.ValidateModelBulkIDs(op, ids)
}

func (r modelRows) Read(ctx context.Context, tx pgx.Tx, id modeldeployment.ModelDeploymentID, op errcode.Operation) (deployment.ModelDeployment, error) {
	rows, err := r.s.q.GetModelDeployments(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return deployment.ModelDeployment{}, db.TranslateError(err, r.Type(), op)
	}
	if len(rows) == 0 {
		return deployment.ModelDeployment{}, deployment.ModelNotFound(op)
	}
	return toModelDeployment(rows[0]), nil
}

// ReadMany is Read of several rows in one statement, the read of BulkGet.
func (r modelRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []modeldeployment.ModelDeploymentID, op errcode.Operation) (map[modeldeployment.ModelDeploymentID]deployment.ModelDeployment, error) {
	list := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		list[i] = id.UUID()
	}
	rows, err := r.s.q.GetModelDeployments(ctx, tx, list)
	if err != nil {
		return nil, db.TranslateError(err, r.Type(), op)
	}
	out := make(map[modeldeployment.ModelDeploymentID]deployment.ModelDeployment, len(rows))
	for _, row := range rows {
		m := toModelDeployment(row)
		out[m.ID] = m
	}
	return out, nil
}

func toModelDeployment(r sqlgen.GetModelDeploymentsRow) deployment.ModelDeployment {
	out := deployment.ModelDeployment{ID: r.ID, CreatedAt: r.CreatedAt.Time, DesiredState: deployment.DesiredState(r.DesiredState)}
	if c := r.CurrentRevisionID; c.Valid {
		id := entity.NewFieldID[deployment.ModelRevisionKind](c.UUID)
		out.CurrentRevisionID = &id
	}
	return out
}

// GetModel returns a model deployment with the READ of it, read from the primary. A read
// records no audit entry.
func (s *Store) GetModel(ctx context.Context, id modeldeployment.ModelDeploymentID) (deployment.ModelDeployment, error) {
	return standard.Get(ctx, s.std, modelRows{s: s}, id)
}

// BulkGetModel reads each model deployment of ids. One the acting user cannot read or that does
// not exist is in Failed.
func (s *Store) BulkGetModel(ctx context.Context, ids []modeldeployment.ModelDeploymentID) (query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment], error) {
	return standard.BulkGet(ctx, s.std, modelRows{s: s}, ids)
}
