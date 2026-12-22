package artifactrevisionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Get returns a revision, read from the primary, under the READ of its artifact. A revision
// that does not exist and one the caller may not read are the same failure for a caller that
// is not a superadmin. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error) {
	return pipeline.Read(ctx, s.std.Pipeline, revisionRead{s: s, id: id})
}

type revisionRead struct {
	s  *Store
	id entity.ArtifactRevisionID
}

func (revisionRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: artifactrevision.ReadOperation()}
}

func (revisionRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r revisionRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.owners(ctx, tx, []entity.ArtifactRevisionID{r.id})
}

func (r revisionRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (artifactrevision.Revision, error) {
	got, err := r.s.q.GetArtifactRevision(ctx, tx, r.id.UUID())
	if err != nil {
		return artifactrevision.Revision{}, db.TranslateError(err, artifactrevision.Type(), errcode.Read)
	}
	return toRevision(got), nil
}

// BulkGet reads revisions by id, one answer per id, under the READ of the artifact of each.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ArtifactRevisionID) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &revisionsByID{s: s, ids: ids})
}

type revisionsByID struct {
	s   *Store
	ids []entity.ArtifactRevisionID
}

func (*revisionsByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: artifactrevision.BulkReadOperation(), Kind: rbac.BulkFieldOwners}
}

func (*revisionsByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *revisionsByID) Items() []entity.ArtifactRevisionID { return r.ids }

func (*revisionsByID) Targets(entity.ArtifactRevisionID) []entity.RuntimeID { return nil }

func (r *revisionsByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.ArtifactRevisionID) ([]entity.RuntimeID, error) {
	return r.s.owners(ctx, tx, items)
}

func (r *revisionsByID) Read(ctx context.Context, tx pgx.Tx, id entity.ArtifactRevisionID) (artifactrevision.Revision, error) {
	got, err := r.s.q.GetArtifactRevision(ctx, tx, id.UUID())
	if err != nil {
		return artifactrevision.Revision{}, db.TranslateError(err, artifactrevision.Type(), errcode.Read)
	}
	return toRevision(got), nil
}

// ListByArtifact reads one page of the revisions under each artifact of in.Artifacts in one
// statement: the filter, the order, the page and the skip apply to each artifact on its own.
// The permission is the READ of each artifact, and an artifact the acting user may not read is
// in Failed with Forbidden. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (s *Store) ListByArtifact(ctx context.Context, in artifactrevision.ArtifactListInput) (query.Partial[entity.ArtifactID, artifactrevision.ArtifactList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, artifactListRead{s: s, in: in})
}

type artifactListRead struct {
	s  *Store
	in artifactrevision.ArtifactListInput
}

func (artifactListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: artifactrevision.ListOperation()}
}

func (artifactListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r artifactListRead) Parents() []entity.ArtifactID { return r.in.Artifacts }

func (artifactListRead) Targets(context.Context, pgx.Tx, []entity.ArtifactID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r artifactListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ArtifactID, _ pipeline.Readable) ([]artifactrevision.ArtifactList, error) {
	s, in := r.s, r.in
	order := in.Order
	if order == nil {
		order = []query.Order[artifactrevision.OrderField]{{Field: artifactrevision.OrderCreatedAt, Direction: query.Desc}}
	}
	resolved, err := search.Resolve(s.spec, s.orders, order)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[artifactrevision.Revision, entity.ArtifactID]{
		Parents:   parents,
		Column:    schema.ArtifactRevisionsArtifactID,
		Query:     search.Query{Where: filterCond(in.Filter), Order: resolved, Page: in.Page, Columns: revisionColumns(), Skip: in.Skip},
		ParentKey: revisionArtifact{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]artifactrevision.ArtifactList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[artifactrevision.Revision]{Items: []artifactrevision.Revision{}}
		}
		out[i] = artifactrevision.ArtifactList{ArtifactID: p, Page: page}
	}
	return out, nil
}

// revisionArtifact names the artifact of a revision row of a partitioned search.
type revisionArtifact struct{}

func (revisionArtifact) ParentOf(v artifactrevision.Revision) entity.ArtifactID { return v.ArtifactID }

// GlobalSearch searches the revisions of the whole table (a superadmin or a monitor). A
// caller that may not read all the artifacts reads the revisions per artifact through
// ListByArtifact.
func (s *Store) GlobalSearch(ctx context.Context, in artifactrevision.SearchInput) (query.Result[artifactrevision.Revision], error) {
	return pipeline.Read(ctx, s.std.Pipeline, searchRead{s: s, in: in})
}

type searchRead struct {
	s  *Store
	in artifactrevision.SearchInput
}

func (searchRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: artifactrevision.SearchOperation()}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[artifactrevision.Revision], error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, r.in.Order)
	if err != nil {
		return query.Result[artifactrevision.Revision]{}, err
	}
	return r.s.searcher.Global(ctx, tx, search.Query{
		Where: filterCond(r.in.Filter), Order: order, Page: r.in.Page, Columns: revisionColumns(), Skip: r.in.Skip,
	})
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f artifactrevision.Filter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, plainUUIDCond(schema.ArtifactRevisionsID, *f.FieldID))
	}
	if f.ArtifactID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRevisionsArtifactID, *f.ArtifactID, false, entity.NewID[entity.ArtifactKind]))
	}
	if f.Version != nil {
		cs = append(cs, search.Match(schema.ArtifactRevisionsVersion, *f.Version))
	}
	if f.SizeBytes != nil {
		cs = append(cs, search.IntNullable(schema.ArtifactRevisionsSizeBytes, *f.SizeBytes))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ArtifactRevisionsDesiredState, f.DesiredState, true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ArtifactRevisionsState, f.State, false))
	}
	if f.RemoteState != nil {
		cs = append(cs, enumCond(schema.ArtifactRevisionsRemoteState, f.RemoteState, true))
	}
	if f.StorageNamespaceID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRevisionsStorageNamespaceID, *f.StorageNamespaceID, true, entity.NewID[entity.StorageNamespaceKind]))
	}
	if f.TargetVFolderID != nil {
		cs = append(cs, uuidCond(schema.ArtifactRevisionsTargetVfolderID, *f.TargetVFolderID, true, entity.NewID[entity.VFolderKind]))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRevisionsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ArtifactRevisionsUpdatedAt, *f.UpdatedAt))
	}
	if f.SourceUpdatedAt != nil {
		cs = append(cs, search.TimeNullable(schema.ArtifactRevisionsSourceUpdatedAt, *f.SourceUpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []artifactrevision.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the typed id column col into a condition. The not operators
// of a column that may be NULL match its NULL rows too.
func uuidCond[T search.TypedID](col schema.Col[T], f query.UUIDFilter, nullable bool, conv func(uuid.UUID) T) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, conv(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, negate(col, search.Eq(col, conv(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In, conv)...))
	}
	if f.NotIn != nil {
		cs = append(cs, negate(col, search.Or(uuidConds(col, f.NotIn, conv)...), nullable))
	}
	return search.And(cs...)
}

func uuidConds[T search.TypedID](col schema.Col[T], ids []uuid.UUID, conv func(uuid.UUID) T) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, conv(id))
	}
	return out
}

// enumCond turns an enum filter on col into a condition.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, negate(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, negate(col, enumAnyOf(col, f.NotIn), nullable))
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

// plainUUIDCond turns a UUID filter on a column of plain uuid.UUID into a condition.
func plainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(plainUUIDs(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(plainUUIDs(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func plainUUIDs(col schema.Col[uuid.UUID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, id)
	}
	return out
}

// negate is the not of c on col: a column that may be NULL matches its NULL rows too.
func negate[T any](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}
