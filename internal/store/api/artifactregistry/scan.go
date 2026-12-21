package artifactregistrystore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/artifactregistry/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// scanSearch is the searcher of artifact_registry_scans, the page of the scans of a registry.
type scanSearch struct {
	spec     *search.Spec
	searcher *search.Searcher[artifactregistry.Scan]
	orders   search.OrderMap[scanOrder]
}

// scanOrder is the order key of the scans of a registry: the newest first.
type scanOrder int

const scanOrderCreatedAt scanOrder = iota

func newScanSearch() (scanSearch, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ArtifactRegistryScans,
		Entity:    artifactregistry.ScanType(),
		ID:        schema.ArtifactRegistryScansID,
		CreatedAt: schema.ArtifactRegistryScansCreatedAt,
	})
	if err != nil {
		return scanSearch{}, err
	}
	return scanSearch{
		spec:     spec,
		searcher: search.New(spec, scanScanner{}),
		orders: search.OrderMap[scanOrder]{
			scanOrderCreatedAt: search.Col(schema.ArtifactRegistryScansCreatedAt),
		},
	}, nil
}

func scanColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ArtifactRegistryScansID, schema.ArtifactRegistryScansArtifactRegistryID, schema.ArtifactRegistryScansOptions,
		schema.ArtifactRegistryScansDesiredState, schema.ArtifactRegistryScansState,
		schema.ArtifactRegistryScansArtifactRevisionID,
		schema.ArtifactRegistryScansCreatedAt, schema.ArtifactRegistryScansUpdatedAt,
	}
}

// scanScanner reads a row of artifact_registry_scans.
type scanScanner struct{}

func (scanScanner) Scan(r search.Row) (artifactregistry.Scan, error) {
	var id uuid.UUID
	var v artifactregistry.Scan
	var opts []byte
	var desired *string
	var state string
	var revision *uuid.UUID
	if err := r.Scan(&id, &v.RegistryID, &opts, &desired, &state, &revision, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return artifactregistry.Scan{}, err
	}
	return finishScan(v, scanRaw{id: id, opts: opts, desired: desired, state: state, revision: revision})
}

// scanRaw is the columns of a scan row that need conversion.
type scanRaw struct {
	id      uuid.UUID
	opts    []byte
	desired *string
	state   string
	// revision is the artifact_revision_id column.
	revision *uuid.UUID
}

func finishScan(v artifactregistry.Scan, raw scanRaw) (artifactregistry.Scan, error) {
	id, opts, desired, state := raw.id, raw.opts, raw.desired, raw.state
	v.ID = entity.NewFieldID[entity.ArtifactRegistryScanKind](id)
	if len(opts) > 0 {
		if err := json.Unmarshal(opts, &v.Options); err != nil {
			return artifactregistry.Scan{}, err
		}
	}
	if desired != nil {
		v.DesiredState = artifactregistry.ScanDesiredState(*desired)
	}
	v.State = artifactregistry.ScanState(state)
	if raw.revision != nil {
		id := entity.NewFieldID[entity.ArtifactRevisionKind](*raw.revision)
		v.ArtifactRevisionID = &id
	}
	return v, nil
}

func toScan(r sqlgen.ArtifactRegistryScan) (artifactregistry.Scan, error) {
	var desired *string
	if r.DesiredState.Valid {
		desired = &r.DesiredState.String
	}
	var revision *uuid.UUID
	if r.ArtifactRevisionID.Valid {
		revision = &r.ArtifactRevisionID.UUID
	}
	return finishScan(artifactregistry.Scan{
		RegistryID: r.ArtifactRegistryID,
		CreatedAt:  r.CreatedAt.Time,
		UpdatedAt:  r.UpdatedAt.Time,
	}, scanRaw{id: r.ID, opts: r.Options, desired: desired, state: r.State, revision: revision})
}

// RequestScan adds a scan request to a registry: a scan row in the state pending with the
// request succeeded, and answers it. The worker runs it. A registry whose entity extension is
// disabled, or that has a scan that has not finished, is a conflict. The gate is the UPDATE of
// the registry.
func (s *Store) RequestScan(ctx context.Context, in artifactregistry.ScanInput) (artifactregistry.Scan, error) {
	if err := in.Validate(); err != nil {
		return artifactregistry.Scan{}, err
	}
	v, err := pipeline.Write(ctx, s.std.Pipeline, scanWrite{s: s, in: in})
	if err != nil {
		return artifactregistry.Scan{}, err
	}
	s.std.Wakeup.Notify(artifactregistry.ScanType())
	return v, nil
}

type scanWrite struct {
	s  *Store
	in artifactregistry.ScanInput
}

func (w scanWrite) Requirement() rbac.Requirement {
	op := artifactregistry.ScanOperation()
	if w.in.Import {
		op = artifactregistry.ImportModelOperation()
	}
	return rbac.SingleRequirement{Op: op, ID: w.in.RegistryID.Runtime()}
}

// References is the READ of the credential and the UPDATE of the vfolder an import names.
func (w scanWrite) References() []rbac.Requirement {
	var refs []rbac.Requirement
	if c := w.in.CredentialID; c != nil {
		refs = append(refs, rbac.SingleRequirement{Op: artifactregistry.ReadCredentialOperation(), ID: c.Runtime()})
	}
	if v := w.in.TargetVFolderID; v != nil {
		refs = append(refs, rbac.SingleRequirement{Op: artifactregistry.UpdateVFolderOperation(), ID: v.Runtime()})
	}
	return refs
}

func (w scanWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactregistry.Scan, error) {
	s := w.s
	reg, found, err := db.Optional(s.q.LockArtifactRegistry(ctx, tx, w.in.RegistryID))
	if err != nil {
		return artifactregistry.Scan{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
	}
	if !found {
		return artifactregistry.Scan{}, errcode.NewEntity(artifactregistry.Type(), errcode.Update, errcode.NotFound)
	}
	if !s.exts.Enabled(entityext.Name(reg.Type)) {
		return artifactregistry.Scan{}, artifactregistry.ScanConflict("the artifact registry type " + reg.Type + " is disabled")
	}
	if w.in.Import {
		model := w.in.Options.Models[0].ModelID
		active, err := s.q.HasActiveModelImport(ctx, tx, sqlgen.HasActiveModelImportParams{ArtifactRegistryID: w.in.RegistryID, ModelID: model})
		if err != nil {
			return artifactregistry.Scan{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
		}
		if active {
			return artifactregistry.Scan{}, artifactregistry.ModelImportConflict(model)
		}
	} else {
		active, err := s.q.HasActiveScan(ctx, tx, w.in.RegistryID)
		if err != nil {
			return artifactregistry.Scan{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
		}
		if active {
			return artifactregistry.Scan{}, artifactregistry.ScanConflict("the artifact registry has a scan that has not finished")
		}
	}
	if w.in.CredentialID != nil {
		if err := s.checkCredential(ctx, tx, credentialCheck{op: errcode.Update, typ: reg.Type, id: w.in.CredentialID}); err != nil {
			return artifactregistry.Scan{}, err
		}
	}
	opts, err := json.Marshal(w.in.Options)
	if err != nil {
		return artifactregistry.Scan{}, err
	}
	created, err := s.q.CreateArtifactRegistryScan(ctx, tx, sqlgen.CreateArtifactRegistryScanParams{
		ArtifactRegistryID: w.in.RegistryID, Options: opts,
		CredentialID: w.in.CredentialID, ImportRequested: w.in.Import, TargetVfolderID: w.in.TargetVFolderID,
	})
	if err != nil {
		return artifactregistry.Scan{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
	}
	v, err := toScan(created)
	if err != nil {
		return artifactregistry.Scan{}, err
	}
	target := v.Target()
	if err := s.history.RecordState(ctx, tx, history.StateChange{
		Target: target, To: lifecycle.State(artifactregistry.ScanPending), Phase: "create",
	}); err != nil {
		return artifactregistry.Scan{}, err
	}
	err = s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
		Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredState(artifactregistry.ScanDesiredSucceeded),
	})
	return v, err
}

// ImportModel requests the import of one model: a scan of the model that carries the import,
// answered as the scan. The worker reads the model with the credential named, else the one of
// the registry, adds the artifact and the revision, and requests the import of the revision
// when it is scanned and has no request. The gate is the READ of the registry, the READ of the
// credential and, for a vfolder, its UPDATE; the artifact is made by the worker, so no
// permission of the artifact is asked. The conflicts are those of RequestScan.
func (s *Store) ImportModel(ctx context.Context, in artifactregistry.ImportModelInput) (artifactregistry.Scan, error) {
	return s.RequestScan(ctx, in.Scan())
}

// GetScan reads one scan under the READ of its registry, from the primary. A scan that does
// not exist and one the caller may not read are the same failure for a caller that is not a
// superadmin.
func (s *Store) GetScan(ctx context.Context, id entity.ArtifactRegistryScanID) (artifactregistry.Scan, error) {
	return pipeline.Read(ctx, s.std.Pipeline, scanRead{s: s, id: id})
}

type scanRead struct {
	s  *Store
	id entity.ArtifactRegistryScanID
}

func (scanRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: artifactregistry.ReadScanOperation()}
}

func (scanRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r scanRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := r.s.q.ListScanOwners(ctx, tx, []uuid.UUID{r.id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, artifactregistry.ScanType(), errcode.Read)
	}
	if len(owners) == 0 {
		return nil, errcode.NewEntity(artifactregistry.ScanType(), errcode.Read, errcode.NotFound)
	}
	return []entity.RuntimeID{owners[0].ArtifactRegistryID.Runtime()}, nil
}

func (r scanRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactregistry.Scan, error) {
	got, err := r.s.q.GetArtifactRegistryScan(ctx, tx, r.id.UUID())
	if err != nil {
		return artifactregistry.Scan{}, db.TranslateError(err, artifactregistry.ScanType(), errcode.Read)
	}
	return toScan(got)
}

// ListScans reads one page of the scans under each registry of in.Registries: the filter and
// the page apply to each registry on its own, newest first. The permission is the READ of each
// registry, and a registry the acting user may not read is in Failed with Forbidden. It reads
// from the standby when the standby replayed the write positions of the request.
func (s *Store) ListScans(ctx context.Context, in artifactregistry.ScanListInput) (query.Partial[entity.ArtifactRegistryID, artifactregistry.ScanList], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, scanList{s: s, in: in})
}

type scanList struct {
	s  *Store
	in artifactregistry.ScanListInput
}

func (scanList) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: artifactregistry.ListScansOperation(), Kind: rbac.BulkEntities}
}

func (scanList) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scanList) Items() []entity.ArtifactRegistryID { return r.in.Registries }

func (scanList) Targets(id entity.ArtifactRegistryID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (r scanList) Read(ctx context.Context, tx pgx.Tx, id entity.ArtifactRegistryID) (artifactregistry.ScanList, error) {
	var cs []search.Cond
	if f := r.in.Filter.State; f != nil {
		cs = append(cs, enumCond(schema.ArtifactRegistryScansState, f))
	}
	if f := r.in.Filter.CreatedAt; f != nil {
		cs = append(cs, search.Time(schema.ArtifactRegistryScansCreatedAt, *f))
	}
	order, err := search.Resolve(r.s.scans.spec, r.s.scans.orders, []query.Order[scanOrder]{
		{Field: scanOrderCreatedAt, Direction: query.Desc},
	})
	if err != nil {
		return artifactregistry.ScanList{}, err
	}
	pages, err := search.Partitioned(ctx, r.s.scans.searcher, tx, search.Partition[artifactregistry.Scan, entity.ArtifactRegistryID]{
		Parents:   []entity.ArtifactRegistryID{id},
		Column:    schema.ArtifactRegistryScansArtifactRegistryID,
		Query:     search.Query{Where: search.And(cs...), Order: order, Page: r.in.Page, Columns: scanColumns(), Skip: r.in.Skip},
		ParentKey: scanParent{},
	})
	if err != nil {
		return artifactregistry.ScanList{}, err
	}
	page, ok := pages[id]
	if !ok {
		page = query.Result[artifactregistry.Scan]{Items: []artifactregistry.Scan{}}
	}
	return artifactregistry.ScanList{RegistryID: id, Page: page}, nil
}

// scanParent names the registry of a scan row of a partitioned search.
type scanParent struct{}

func (scanParent) ParentOf(v artifactregistry.Scan) entity.ArtifactRegistryID { return v.RegistryID }

// enumCond turns an enum filter on col into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(enumAnyOf(col, f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// BulkGetScans reads scans by id, one answer per id, under the READ of the registry of each. A
// scan that does not exist and one the caller may not read are the same failure for a caller
// that is not a superadmin.
func (s *Store) BulkGetScans(ctx context.Context, ids []entity.ArtifactRegistryScanID) (query.Partial[entity.ArtifactRegistryScanID, artifactregistry.Scan], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &scansByID{s: s, ids: ids})
}

// scansByID is the bulk read of BulkGetScans.
type scansByID struct {
	s      *Store
	ids    []entity.ArtifactRegistryScanID
	owners map[entity.ArtifactRegistryScanID]entity.ArtifactRegistryID
}

func (*scansByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: artifactregistry.BulkReadScanOperation(), Kind: rbac.BulkFieldOwners}
}

func (*scansByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *scansByID) Items() []entity.ArtifactRegistryScanID { return r.ids }

func (*scansByID) Targets(entity.ArtifactRegistryScanID) []entity.RuntimeID { return nil }

func (r *scansByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.ArtifactRegistryScanID) ([]entity.RuntimeID, error) {
	uuids := make([]uuid.UUID, len(items))
	for i, id := range items {
		uuids[i] = id.UUID()
	}
	rows, err := r.s.q.ListScanOwners(ctx, tx, uuids)
	if err != nil {
		return nil, db.TranslateError(err, artifactregistry.ScanType(), errcode.Read)
	}
	r.owners = make(map[entity.ArtifactRegistryScanID]entity.ArtifactRegistryID, len(rows))
	for _, row := range rows {
		r.owners[entity.NewFieldID[entity.ArtifactRegistryScanKind](row.ID)] = row.ArtifactRegistryID
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if owner, ok := r.owners[id]; ok {
			out[i] = owner.Runtime()
		}
	}
	return out, nil
}

func (r *scansByID) Read(ctx context.Context, tx pgx.Tx, id entity.ArtifactRegistryScanID) (artifactregistry.Scan, error) {
	got, err := r.s.q.GetArtifactRegistryScan(ctx, tx, id.UUID())
	if err != nil {
		return artifactregistry.Scan{}, db.TranslateError(err, artifactregistry.ScanType(), errcode.Read)
	}
	return toScan(got)
}
