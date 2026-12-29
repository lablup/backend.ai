package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// modelRevisionColumns are the columns modelRevisionScanner reads, in order. The slots, the
// mounts and the preset values are in other tables and are read after the page.
func modelRevisionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ModelRevisionsID, schema.ModelRevisionsModelDeploymentID, schema.ModelRevisionsRevisionNumber,
		schema.ModelRevisionsDeploymentRevisionID, schema.ModelRevisionsImageID, schema.ModelRevisionsClusterMode,
		schema.ModelRevisionsClusterSize, schema.ModelRevisionsResourceOpts, schema.ModelRevisionsEnviron,
		schema.ModelRevisionsRuntimeVariantID, schema.ModelRevisionsModelVfolderID, schema.ModelRevisionsModelMountDestination,
		schema.ModelRevisionsModelMountSubpath, schema.ModelRevisionsModelMountPermission,
		schema.ModelRevisionsModelDefinitionPath, schema.ModelRevisionsModelDefinitionOverride,
		schema.ModelRevisionsRevisionPresetID, schema.ModelRevisionsDeviceModelID, schema.ModelRevisionsCreatedAt,
		schema.ModelRevisionsRecipeRevisionID, schema.ModelRevisionsRecipeConfigurationID, schema.ModelRevisionsRecipeChangedFields,
		schema.ModelRevisionsCudaDevices,
	}
}

type modelRevisionScanner struct{}

func (modelRevisionScanner) Scan(r search.Row) (deployment.ModelRevision, error) {
	var v deployment.ModelRevision
	var id uuid.UUID
	var deploymentRevision *uuid.UUID
	var mode string
	var opts, environ, override []byte
	m := &v.ModelMount
	if err := r.Scan(
		&id, &v.ModelDeploymentID, &v.RevisionNumber, &deploymentRevision, &v.ImageID, &mode, &v.ClusterSize, &opts, &environ,
		&v.RuntimeVariantID, &m.VFolderID, &m.Destination, &m.Subpath, &m.Permission, &m.DefinitionPath, &override,
		&v.RevisionPresetID, &v.DeviceModelID, &v.CreatedAt,
		&v.Recipe.RevisionID, &v.Recipe.ConfigurationID, &v.Recipe.ChangedFields, &v.CudaDevices,
	); err != nil {
		return deployment.ModelRevision{}, err
	}
	v.ID = entity.NewFieldID[deployment.ModelRevisionKind](id)
	if deploymentRevision != nil {
		rev := entity.NewFieldID[deployment.RevisionKind](*deploymentRevision)
		v.DeploymentRevisionID = &rev
	}
	v.ClusterMode, v.ResourceOpts, v.Environ, v.ModelDefinitionOverride = deployment.ClusterMode(mode), opts, environ, override
	return v, nil
}

func (s *Store) initModelRevisions() error {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ModelRevisions, Entity: modeldeployment.Kind{}.Type(), ID: schema.ModelRevisionsID,
		CreatedAt: schema.ModelRevisionsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{modeldeployment.Kind{}.Type(): schema.ModelRevisionsModelDeploymentID},
	})
	if err != nil {
		return err
	}
	s.modelRevisionSearch = searchOf[deployment.ModelRevision]{searcher: search.New(spec, modelRevisionScanner{}), fill: s.fillModelRevisions}
	return nil
}

// SearchModelRevisions reads a page of the model revisions of one model deployment, revision
// number descending, with the READ of it.
func (s *Store) SearchModelRevisions(ctx context.Context, id modeldeployment.ModelDeploymentID, page query.Page, skip query.Skip) (query.Result[deployment.ModelRevision], error) {
	q := search.Query{
		Order:   []search.OrderBy{{Ref: search.Col(schema.ModelRevisionsRevisionNumber), Direction: query.Desc}},
		Page:    page,
		Skip:    skip,
		Columns: modelRevisionColumns(),
	}
	run := s.modelRevisionSearch.scoped([]entity.RuntimeID{id.Runtime()}, q)
	req := rbac.SingleRequirement{Op: deployment.SearchModelRevisionsOperation(), ID: deploymentOf(id).Runtime()}
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.ModelRevision]{req: req, run: run})
}

// BulkGetModelRevision reads each model revision of ids with the READ of its model deployment.
// One the caller may not read or that does not exist is in Failed.
func (s *Store) BulkGetModelRevision(ctx context.Context, ids []deployment.ModelRevisionID) (query.Partial[deployment.ModelRevisionID, deployment.ModelRevision], error) {
	uuidOf := func(id deployment.ModelRevisionID) uuid.UUID { return id.UUID() }
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.ModelRevisionID, deployment.ModelRevision]{
		op: deployment.BulkGetModelRevisionOperation(), ids: ids,
		owners: func(ctx context.Context, tx pgx.Tx, items []deployment.ModelRevisionID) ([]entity.RuntimeID, error) {
			rows, err := s.q.ModelRevisionOwners(ctx, tx, uuidsOf(items, uuidOf))
			if err != nil {
				return nil, db.TranslateError(err, modeldeployment.Kind{}.Type(), errcode.Read)
			}
			m := make(map[uuid.UUID]modeldeployment.ModelDeploymentID, len(rows))
			for _, r := range rows {
				m[r.ID] = r.ModelDeploymentID
			}
			out := make([]entity.RuntimeID, len(items))
			for i, it := range items {
				if d, ok := m[it.UUID()]; ok {
					out[i] = deploymentOf(d).Runtime()
				}
			}
			return out, nil
		},
		load: s.loadModelRevisions,
	})
}

// loadModelRevisions reads the model revisions of ids.
func (s *Store) loadModelRevisions(ctx context.Context, tx pgx.Tx, ids []deployment.ModelRevisionID) (map[deployment.ModelRevisionID]deployment.ModelRevision, error) {
	return byID[deployment.ModelRevisionID, deployment.ModelRevision]{
		rows: s.modelRevisionSearch, col: schema.ModelRevisionsID, cols: modelRevisionColumns(),
		uuidOf: func(id deployment.ModelRevisionID) uuid.UUID { return id.UUID() },
		keyOf:  func(v deployment.ModelRevision) deployment.ModelRevisionID { return v.ID },
	}.load(ctx, tx, ids)
}

// fillModelRevisions sets the slots, the mounts and the preset values of the model revisions.
func (s *Store) fillModelRevisions(ctx context.Context, tx pgx.Tx, items []deployment.ModelRevision) error {
	typ, op := modeldeployment.Kind{}.Type(), errcode.Read
	ids := make([]uuid.UUID, len(items))
	at := make(map[uuid.UUID]int, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
		at[ids[i]] = i
	}
	slots, err := s.q.ListModelRevisionSlots(ctx, tx, ids)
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
		i := at[sl.ModelRevisionID]
		items[i].Slots = append(items[i].Slots, deployment.SlotQuantity{TypeID: sl.ResourceSlotTypeID, SlotName: names[sl.ResourceSlotTypeID], Quantity: sl.Quantity})
	}
	mounts, err := s.q.ListModelRevisionMounts(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, m := range mounts {
		i := at[m.ModelRevisionID]
		items[i].Mounts = append(items[i].Mounts, deployment.RevisionMount{VFolderID: m.VfolderID, Destination: textPtr(m.MountDestination), Permission: m.MountPermission, Subpath: textPtr(m.Subpath)})
	}
	values, err := s.q.ListModelRevisionPresetValues(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	for _, v := range values {
		i := at[v.ModelRevisionID]
		items[i].PresetValues = append(items[i].PresetValues, deployment.PresetValue{
			RuntimeVariantPresetID: v.RuntimeVariantPresetID, PresetTarget: v.PresetTarget, ValueType: v.ValueType, Key: v.Key, Value: v.Value,
		})
	}
	return nil
}
