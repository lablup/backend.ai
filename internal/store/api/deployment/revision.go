package deploymentstore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// revisionColumns are the columns revisionScanner reads, in order. The slots, the mounts and the
// preset values are in other tables and are read after the page.
func revisionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentRevisionsID, schema.DeploymentRevisionsDeploymentID, schema.DeploymentRevisionsRevisionNumber,
		schema.DeploymentRevisionsImageID, schema.DeploymentRevisionsResourceGroupID, schema.DeploymentRevisionsClusterMode,
		schema.DeploymentRevisionsClusterSize, schema.DeploymentRevisionsResourceOpts, schema.DeploymentRevisionsRuntimeVariantID,
		schema.DeploymentRevisionsEnviron, schema.DeploymentRevisionsModelVfolderID, schema.DeploymentRevisionsModelMountDestination,
		schema.DeploymentRevisionsModelMountSubpath, schema.DeploymentRevisionsModelMountPermission,
		schema.DeploymentRevisionsModelDefinitionPath, schema.DeploymentRevisionsModelDefinition,
		schema.DeploymentRevisionsStartupCommand, schema.DeploymentRevisionsBootstrapScript, schema.DeploymentRevisionsCallbackURL,
		schema.DeploymentRevisionsTerminationGracePeriod, schema.DeploymentRevisionsRevisionPresetID,
		schema.DeploymentRevisionsHealthCheckPort, schema.DeploymentRevisionsHealthCheckPath,
		schema.DeploymentRevisionsHealthCheckInterval, schema.DeploymentRevisionsHealthCheckMaxRetries,
		schema.DeploymentRevisionsHealthCheckInitialDelay, schema.DeploymentRevisionsHealthCheckMaxWaitTime,
		schema.DeploymentRevisionsHealthCheckExpectedStatusCode, schema.DeploymentRevisionsMetricsPort,
		schema.DeploymentRevisionsMetricsPath, schema.DeploymentRevisionsDeviceModelID,
		schema.DeploymentRevisionsCreatedAt, schema.DeploymentRevisionsRecipeRevisionID,
		schema.DeploymentRevisionsRecipeConfigurationID, schema.DeploymentRevisionsRecipeChangedFields,
		schema.DeploymentRevisionsCudaDevices,
	}
}

type revisionScanner struct{}

func (revisionScanner) Scan(r search.Row) (deployment.Revision, error) {
	var v deployment.Revision
	var id uuid.UUID
	var mode string
	var opts, environ, def []byte
	var mount deployment.ModelMount
	var checks revisionChecks
	if err := r.Scan(
		&id, &v.DeploymentID, &v.RevisionNumber, &v.ImageID, &v.ResourceGroupID, &mode, &v.ClusterSize, &opts, &v.RuntimeVariantID,
		&environ, &mount.VFolderID, &mount.Destination, &mount.Subpath, &mount.Permission,
		&mount.DefinitionPath, &def, &v.StartupCommand, &v.BootstrapScript, &v.CallbackURL, &v.TerminationGracePeriod,
		&v.RevisionPresetID, &checks.port, &checks.path, &checks.interval, &checks.maxRetries, &checks.initialDelay,
		&checks.maxWaitTime, &checks.statusCode, &checks.metricsPort, &checks.metricsPath, &v.DeviceModelID, &v.CreatedAt,
		&v.Recipe.RevisionID, &v.Recipe.ConfigurationID, &v.Recipe.ChangedFields, &v.CudaDevices,
	); err != nil {
		return deployment.Revision{}, err
	}
	v.ID = entity.NewFieldID[deployment.RevisionKind](id)
	v.ClusterMode, v.ResourceOpts, v.Environ, v.ModelDefinition = deployment.ClusterMode(mode), opts, environ, def
	if v.RuntimeVariantID != nil {
		v.ModelMount = &mount
	}
	v.HealthCheck, v.MetricsEndpoint = checks.healthCheck(), checks.metricsEndpoint()
	return v, nil
}

// revisionChecks are the columns of the health check and the metrics endpoint. The columns of
// each are all NULL or none, which the table checks.
type revisionChecks struct {
	port, maxRetries, statusCode, metricsPort *int32
	path, metricsPath                         *string
	interval, initialDelay, maxWaitTime       *float64
}

func (c revisionChecks) healthCheck() *deployment.HealthCheck {
	if c.port == nil {
		return nil
	}
	return &deployment.HealthCheck{
		Port: *c.port, Path: *c.path, Interval: *c.interval, MaxRetries: *c.maxRetries, InitialDelay: *c.initialDelay,
		MaxWaitTime: *c.maxWaitTime, ExpectedStatusCode: *c.statusCode,
	}
}

func (c revisionChecks) metricsEndpoint() *deployment.MetricsEndpoint {
	if c.metricsPort == nil {
		return nil
	}
	return &deployment.MetricsEndpoint{Port: *c.metricsPort, Path: *c.metricsPath}
}

func (s *Store) initRevisions() error {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.DeploymentRevisions, Entity: deployment.Type(), ID: schema.DeploymentRevisionsID,
		CreatedAt: schema.DeploymentRevisionsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{deployment.Type(): schema.DeploymentRevisionsDeploymentID},
	})
	if err != nil {
		return err
	}
	s.revisionSpec = spec
	s.revisionSearch = searchOf[deployment.Revision]{searcher: search.New(spec, revisionScanner{}), fill: s.fillRevisions}
	s.revisionOrders = search.OrderMap[deployment.RevisionOrder]{
		deployment.OrderRevisionNumber:    search.Col(schema.DeploymentRevisionsRevisionNumber),
		deployment.OrderRevisionCreatedAt: search.Col(schema.DeploymentRevisionsCreatedAt),
	}
	return nil
}

// modelValueCond is the condition on a model value of a revision, as fillModelValues answers
// it: model on the model revision the revision was made from, own on a revision with none.
func modelValueCond(own, model search.Cond) search.Cond {
	has := func(where search.Cond) search.Cond {
		return search.Exists(schema.ModelRevisionsDeploymentRevisionID, where)
	}
	return search.Or(search.And(search.Not(has(search.Cond{})), own), has(model))
}

// ownModelCond is the condition of f on a model column of a revision, true or false and never
// NULL: NOT and every then answer a revision with no value as they answer a model revision.
func ownModelCond[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T) search.Cond {
	c := uuidFilterCond(col, f, wrap, true)
	if f.Equals == nil && f.In == nil {
		return c
	}
	return search.And(search.Not(search.IsNull(col)), c)
}

// revisionCond turns a revision filter into a condition.
func revisionCond(f deployment.RevisionFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentRevisionsID, *f.ID, plainUUID, false))
	}
	if f.DeploymentID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentRevisionsDeploymentID, *f.DeploymentID, entity.NewID[entity.DeploymentKind], false))
	}
	if f.RevisionNumber != nil {
		cs = append(cs, search.Int(schema.DeploymentRevisionsRevisionNumber, *f.RevisionNumber))
	}
	if f.ImageID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentRevisionsImageID, *f.ImageID, entity.NewID[entity.ImageKind], true))
	}
	if f.ModelVFolderID != nil {
		cs = append(cs, modelValueCond(
			ownModelCond(schema.DeploymentRevisionsModelVfolderID, *f.ModelVFolderID, entity.NewID[entity.VFolderKind]),
			uuidFilterCond(schema.ModelRevisionsModelVfolderID, *f.ModelVFolderID, entity.NewID[entity.VFolderKind], true)))
	}
	if f.ResourceGroupID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentRevisionsResourceGroupID, *f.ResourceGroupID, entity.NewID[entity.ResourceGroupKind], true))
	}
	if f.RuntimeVariantID != nil {
		cs = append(cs, modelValueCond(
			ownModelCond(schema.DeploymentRevisionsRuntimeVariantID, *f.RuntimeVariantID, entity.NewID[entity.RuntimeVariantKind]),
			uuidFilterCond(schema.ModelRevisionsRuntimeVariantID, *f.RuntimeVariantID, entity.NewID[entity.RuntimeVariantKind], true)))
	}
	if f.RevisionPresetID != nil {
		cs = append(cs, modelValueCond(
			ownModelCond(schema.DeploymentRevisionsRevisionPresetID, *f.RevisionPresetID, entity.NewID[entity.DeploymentPresetKind]),
			uuidFilterCond(schema.ModelRevisionsRevisionPresetID, *f.RevisionPresetID, entity.NewID[entity.DeploymentPresetKind], true)))
	}
	if f.ClusterMode != nil {
		cs = append(cs, enumCond(schema.DeploymentRevisionsClusterMode, f.ClusterMode))
	}
	if f.ClusterSize != nil {
		cs = append(cs, search.Int(schema.DeploymentRevisionsClusterSize, *f.ClusterSize))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentRevisionsCreatedAt, *f.CreatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(mapConds(f.And, revisionCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(mapConds(f.Or, revisionCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(mapConds(f.Not, revisionCond)...)))
	}
	return search.And(cs...)
}

func (s *Store) revisionQuery(in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (search.Query, error) {
	order, err := search.Resolve(s.revisionSpec, s.revisionOrders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: revisionCond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip, Columns: revisionColumns()}, nil
}

// SearchRevisions searches the revisions of one deployment, with the READ of it.
func (s *Store) SearchRevisions(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error) {
	q, err := s.revisionQuery(in)
	if err != nil {
		return query.Result[deployment.Revision]{}, err
	}
	run := s.revisionSearch.scoped(toRuntime(id), q)
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.Revision]{req: rbac.SingleRequirement{Op: deployment.SearchRevisionsOperation(), ID: id.Runtime()}, run: run})
}

// AdminSearchRevisions searches the revisions of the whole table (a superadmin or a monitor).
func (s *Store) AdminSearchRevisions(ctx context.Context, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error) {
	q, err := s.revisionQuery(in)
	if err != nil {
		return query.Result[deployment.Revision]{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.Revision]{req: rbac.GlobalRequirement{Op: deployment.AdminSearchRevisionsOperation()}, run: s.revisionSearch.global(q)})
}

// GetRevision reads a revision by id with the READ of its deployment. A revision that does not
// exist and one of a deployment the caller may not read answer the same.
func (s *Store) GetRevision(ctx context.Context, id deployment.RevisionID) (deployment.Revision, error) {
	return pipeline.Read(ctx, s.std.Pipeline, revisionRead{s: s, id: id})
}

type revisionRead struct {
	s  *Store
	id deployment.RevisionID
}

func (revisionRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: deployment.GetRevisionOperation()}
}

func (revisionRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r revisionRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := r.s.q.RevisionOwners(ctx, tx, []uuid.UUID{r.id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
	}
	if len(owners) == 0 {
		return nil, deployment.NotFound(errcode.Read)
	}
	return []entity.RuntimeID{owners[0].DeploymentID.Runtime()}, nil
}

func (r revisionRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.Revision, error) {
	return r.s.readRevision(ctx, tx, r.id.UUID(), errcode.Read)
}

func (s *Store) readRevision(ctx context.Context, tx pgx.Tx, id uuid.UUID, op errcode.Operation) (deployment.Revision, error) {
	got, err := s.q.GetRevision(ctx, tx, id)
	if err != nil {
		return deployment.Revision{}, db.TranslateError(err, deployment.Type(), op)
	}
	v := deployment.Revision{
		ID: entity.NewFieldID[deployment.RevisionKind](got.ID), DeploymentID: got.DeploymentID, RevisionNumber: got.RevisionNumber,
		ImageID: got.ImageID, ResourceGroupID: got.ResourceGroupID, ClusterMode: deployment.ClusterMode(got.ClusterMode),
		ClusterSize: got.ClusterSize, ResourceOpts: got.ResourceOpts, RuntimeVariantID: got.RuntimeVariantID, Environ: got.Environ,
		ModelDefinition: got.ModelDefinition, StartupCommand: textPtr(got.StartupCommand), BootstrapScript: textPtr(got.BootstrapScript),
		CallbackURL: textPtr(got.CallbackUrl), TerminationGracePeriod: got.TerminationGracePeriod, RevisionPresetID: got.RevisionPresetID,
		DeviceModelID: got.DeviceModelID, CudaDevices: got.CudaDevices, CreatedAt: got.CreatedAt.Time,
		Recipe: recipeentity.Source{
			RevisionID: got.RecipeRevisionID, ConfigurationID: got.RecipeConfigurationID, ChangedFields: got.RecipeChangedFields,
		},
	}
	if got.RuntimeVariantID != nil {
		v.ModelMount = &deployment.ModelMount{
			VFolderID: got.ModelVfolderID, Destination: got.ModelMountDestination, Subpath: textPtr(got.ModelMountSubpath),
			Permission: got.ModelMountPermission, DefinitionPath: textPtr(got.ModelDefinitionPath),
		}
	}
	checks := revisionChecks{
		port: int4Ptr(got.HealthCheckPort), path: textPtr(got.HealthCheckPath), interval: float8Ptr(got.HealthCheckInterval),
		maxRetries: int4Ptr(got.HealthCheckMaxRetries), initialDelay: float8Ptr(got.HealthCheckInitialDelay),
		maxWaitTime: float8Ptr(got.HealthCheckMaxWaitTime), statusCode: int4Ptr(got.HealthCheckExpectedStatusCode),
		metricsPort: int4Ptr(got.MetricsPort), metricsPath: textPtr(got.MetricsPath),
	}
	v.HealthCheck, v.MetricsEndpoint = checks.healthCheck(), checks.metricsEndpoint()
	items := []deployment.Revision{v}
	if err := s.fillRevisions(ctx, tx, items); err != nil {
		return deployment.Revision{}, err
	}
	return items[0], nil
}

// revisionPorts reads the ports of the revisions of ids that are set, one entry for each
// revision, for the route rules.
func (s *Store) revisionPorts(ctx context.Context, tx pgx.Tx, op errcode.Operation, ids ...uuid.NullUUID) ([]deployment.RevisionPorts, error) {
	byID, err := s.revisionPortsByID(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	out := make([]deployment.RevisionPorts, 0, len(byID))
	for _, id := range ids {
		if p, ok := byID[id.UUID]; ok && id.Valid {
			out = append(out, p)
			delete(byID, id.UUID)
		}
	}
	return out, nil
}

// revisionPortsByID is revisionPorts by the id of the revision.
func (s *Store) revisionPortsByID(ctx context.Context, tx pgx.Tx, op errcode.Operation, ids []uuid.NullUUID) (map[uuid.UUID]deployment.RevisionPorts, error) {
	typ := deployment.Type()
	list := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id.Valid && !slices.Contains(list, id.UUID) {
			list = append(list, id.UUID)
		}
	}
	models, err := s.q.ListRevisionModels(ctx, tx, list)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	ports, err := s.q.ListRevisionPorts(ctx, tx, list)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	out := make(map[uuid.UUID]deployment.RevisionPorts, len(models))
	for _, m := range models {
		r := deployment.RevisionPorts{NamesModel: m.NamesModel}
		for _, p := range ports {
			if p.DeploymentRevisionID == m.ID {
				r.Ports = append(r.Ports, deployment.Port{Port: p.Port, Protocol: deployment.PortProtocol(p.Protocol)})
			}
		}
		out[m.ID] = r
	}
	return out, nil
}

// fillRevisions reads the slots, the mounts, the preset values and the ports of the
// revisions in one statement each.
func (s *Store) fillRevisions(ctx context.Context, tx pgx.Tx, items []deployment.Revision) error {
	typ, op := deployment.Type(), errcode.Read
	ids := make([]uuid.UUID, len(items))
	at := make(map[uuid.UUID]int, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
		at[ids[i]] = i
	}
	slots, err := s.q.ListRevisionSlots(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	typeIDs := make([]uuid.UUID, len(slots))
	for i, sl := range slots {
		typeIDs[i] = sl.ResourceSlotTypeID.UUID()
	}
	names := map[entity.ResourceSlotTypeID]string{}
	if len(typeIDs) > 0 {
		list, err := s.q.ListResourceSlotTypesByID(ctx, tx, typeIDs)
		if err != nil {
			return db.TranslateError(err, typ, op)
		}
		for _, n := range list {
			names[n.ID] = n.SlotName
		}
	}
	for _, sl := range slots {
		i := at[sl.DeploymentRevisionID]
		items[i].Slots = append(items[i].Slots, deployment.SlotQuantity{TypeID: sl.ResourceSlotTypeID, SlotName: names[sl.ResourceSlotTypeID], Quantity: sl.Quantity})
	}
	mounts, err := s.q.ListRevisionMounts(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, m := range mounts {
		i := at[m.DeploymentRevisionID]
		items[i].Mounts = append(items[i].Mounts, deployment.RevisionMount{VFolderID: m.VfolderID, Destination: textPtr(m.MountDestination), Permission: m.MountPermission, Subpath: textPtr(m.Subpath)})
	}
	ports, err := s.q.ListRevisionPorts(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, p := range ports {
		i := at[p.DeploymentRevisionID]
		items[i].Ports = append(items[i].Ports, deployment.Port{Port: p.Port, Protocol: deployment.PortProtocol(p.Protocol)})
	}
	values, err := s.q.ListRevisionPresetValuesOf(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, v := range values {
		i := at[v.DeploymentRevisionID]
		items[i].PresetValues = append(items[i].PresetValues, deployment.PresetValue{
			RuntimeVariantPresetID: v.RuntimeVariantPresetID, PresetTarget: v.PresetTarget, ValueType: v.ValueType, Key: v.Key, Value: v.Value,
		})
	}
	return s.fillModelValues(ctx, tx, items)
}

// fillModelValues replaces the model values of each revision made from a model revision with
// those of the model revision: its own columns hold none. A revision with no model revision, of
// a general deployment or of a model deployment that is not migrated, keeps its own.
func (s *Store) fillModelValues(ctx context.Context, tx pgx.Tx, items []deployment.Revision) error {
	typ, op := deployment.Type(), errcode.Read
	ids := make([]uuid.UUID, len(items))
	at := make(map[uuid.UUID]int, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
		at[ids[i]] = i
	}
	models, err := s.q.ListRevisionModelValues(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	if len(models) == 0 {
		return nil
	}
	modelIDs := make([]uuid.UUID, len(models))
	of := make(map[uuid.UUID]int, len(models))
	for n, m := range models {
		i := at[m.DeploymentRevisionID]
		modelIDs[n], of[m.ID] = m.ID, i
		v := &items[i]
		v.RuntimeVariantID, v.ModelDefinition, v.RevisionPresetID = m.RuntimeVariantID, m.ModelDefinitionOverride, m.RevisionPresetID
		v.ModelMount, v.PresetValues = nil, nil
		// A migrated revision that named no model has neither.
		if m.RuntimeVariantID != nil || m.ModelVfolderID != nil {
			v.ModelMount = &deployment.ModelMount{
				VFolderID: m.ModelVfolderID, Destination: m.ModelMountDestination, Subpath: textPtr(m.ModelMountSubpath),
				Permission: m.ModelMountPermission, DefinitionPath: textPtr(m.ModelDefinitionPath),
			}
		}
	}
	values, err := s.q.ListModelRevisionPresetValues(ctx, tx, modelIDs)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, v := range values {
		i := of[v.ModelRevisionID]
		items[i].PresetValues = append(items[i].PresetValues, deployment.PresetValue{
			RuntimeVariantPresetID: v.RuntimeVariantPresetID, PresetTarget: v.PresetTarget, ValueType: v.ValueType, Key: v.Key, Value: v.Value,
		})
	}
	return nil
}

// AddRevision adds a revision to a deployment. The gate is the UPDATE of the deployment with
// the READ of the image and the folders. With Activate the revision becomes the target
// revision, and the worker is woken after the commit. The revisions past revision_history_limit
// are removed, the target revision and the revisions in use kept. file is what the read of
// RevisionFileRequest gave.
func (s *Store) AddRevision(ctx context.Context, in deployment.AddRevisionInput, file deployment.ModelFile) (deployment.Revision, error) {
	if err := in.Validate(); err != nil {
		return deployment.Revision{}, err
	}
	images, err := s.presetImages(ctx, errcode.Update, in.Revision)
	if err != nil {
		return deployment.Revision{}, err
	}
	res, err := pipeline.Write(ctx, s.std.Pipeline, addRevisionWrite{s: s, in: in, images: images, file: file})
	if err != nil {
		return deployment.Revision{}, err
	}
	if res.activated {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return res.revision, nil
}

type addedRevision struct {
	revision  deployment.Revision
	activated bool
}

type addRevisionWrite struct {
	s      *Store
	in     deployment.AddRevisionInput
	images presetImages
	file   deployment.ModelFile
}

func (w addRevisionWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.AddRevisionOperation(), ID: w.in.DeploymentID.Runtime()}
}

func (w addRevisionWrite) References() []rbac.Requirement {
	refs := revisionReferences(errcode.Update, w.in.Revision, w.images)
	return append(refs, recipeReferences(errcode.Update, w.in.Started)...)
}

func (w addRevisionWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (addedRevision, error) {
	op, s := errcode.Update, w.s
	cur, err := s.lockForRevision(ctx, tx, w.in.DeploymentID)
	if err != nil {
		return addedRevision{}, err
	}
	if err := s.lockStartRecipe(ctx, tx, op, w.in.Started); err != nil {
		return addedRevision{}, err
	}
	// A deployment a model deployment owns takes a model revision only. A model deployment that
	// is not migrated is migrated first, and then takes it as one a model deployment owns. A
	// general deployment takes no model.
	owned, namesModel := cur.ManagedBy.Valid, w.in.Revision.NamesModel()
	if !owned && namesModel {
		if owned, err = s.migrateModel(ctx, tx, w.in.DeploymentID); err != nil {
			return addedRevision{}, err
		}
		if !owned {
			return addedRevision{}, deployment.Conflict(op, "a general deployment takes no model: create a model deployment")
		}
	}
	switch {
	case owned && !namesModel:
		return addedRevision{}, deployment.Conflict(op, "the deployment belongs to a model deployment: a revision of it names a model")
	case owned:
		if err := w.in.Revision.ValidateModelRevision(op); err != nil {
			return addedRevision{}, err
		}
	}
	added, err := s.writeRevision(ctx, tx, revisionWrite{cur: cur, in: w.in.Revision, images: w.images, model: owned, file: w.file, started: w.in.Started})
	if err != nil {
		return addedRevision{}, err
	}
	v, err := s.readRevision(ctx, tx, added.revision, op)
	if err != nil {
		return addedRevision{}, err
	}
	return addedRevision{revision: v, activated: w.in.Revision.Activate}, nil
}

// lockForRevision locks the deployment, whose termination is not requested, so that its
// revision numbers are given one after the other.
func (s *Store) lockForRevision(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (sqlgen.LockDeploymentForRevisionRow, error) {
	op := errcode.Update
	cur, found, err := db.Optional(s.q.LockDeploymentForRevision(ctx, tx, id))
	switch {
	case err != nil:
		return cur, db.TranslateError(err, deployment.Type(), op)
	case !found:
		return cur, deployment.NotFound(op)
	}
	return cur, deployment.CheckActivatable(op, deployment.DesiredState(cur.DesiredState))
}

// revisionWrite is a revision to add to a locked deployment. model adds a model revision and
// makes the deployment revision from it.
type revisionWrite struct {
	cur    sqlgen.LockDeploymentForRevisionRow
	in     deployment.RevisionInput
	images presetImages
	model  bool
	file   deployment.ModelFile
	// started is as that of newRevision.
	started *recipeentity.Start
}

// writtenRevision is the ids of what writeRevision wrote; modelRevision is zero without a
// model revision.
type writtenRevision struct {
	revision      uuid.UUID
	modelRevision uuid.UUID
}

// writeRevision writes the revision, activates it when asked and removes the revisions past
// revision_history_limit.
func (s *Store) writeRevision(ctx context.Context, tx pgx.Tx, w revisionWrite) (writtenRevision, error) {
	typ, op, cur := deployment.Type(), errcode.Update, w.cur
	var out writtenRevision
	rv, err := s.resolveRevision(ctx, tx, revisionRequest{op: op, in: w.in, images: w.images, group: cur.ResourceGroupID, convertGPU: !w.model})
	if err != nil {
		return out, err
	}
	next := newRevision{dep: cur.ID, name: cur.Name, group: cur.ResourceGroupID, in: w.in, v: rv, file: w.file, started: w.started}
	if w.model {
		if next, err = s.serveModel(ctx, tx, op, next); err != nil {
			return out, err
		}
	}
	if out.revision, err = s.insertRevision(ctx, tx, op, next); err != nil {
		return out, err
	}
	if w.model {
		model := entity.NewID[modeldeployment.Kind](cur.ID.UUID())
		number, err := s.q.NextModelRevisionNumber(ctx, tx, model)
		if err != nil {
			return out, db.TranslateError(err, typ, op)
		}
		out.modelRevision, err = s.insertModelRevision(ctx, tx, modelRevisionRow{
			op: op, id: model, number: number, deploymentRevision: out.revision, in: w.in, values: rv, started: w.started,
		})
		if err != nil {
			return out, err
		}
	}
	if w.in.Activate {
		if err := s.checkActivation(ctx, tx, activationOf{
			route:    deployment.RouteSettings{OpenToPublic: cur.OpenToPublic, Port: int4Ptr(cur.RoutePort)},
			serving:  []uuid.NullUUID{cur.CurrentRevisionID, cur.TargetRevisionID},
			revision: out.revision, group: cur.ResourceGroupID,
		}); err != nil {
			return out, err
		}
		if err := s.setTarget(ctx, tx, cur.ID, out.revision); err != nil {
			return out, err
		}
	}
	if _, err := s.q.PruneRevisions(ctx, tx, sqlgen.PruneRevisionsParams{DeploymentID: cur.ID, Keep: cur.RevisionHistoryLimit}); err != nil {
		return out, db.TranslateError(err, typ, op)
	}
	return out, nil
}

func (w addRevisionWrite) AuditTargets(addedRevision) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.DeploymentID.Runtime()}
}

func float8Ptr(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}
