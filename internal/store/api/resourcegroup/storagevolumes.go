package resourcegroupstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// StorageVolumeRelations is the answer of the bulk read of the relations of resource groups
// and storage volumes.
type StorageVolumeRelations = query.Partial[resourcegroup.StorageVolumePair, resourcegroup.StorageVolumeRelation]

// StorageVolumeLists is the answer of the list of the relations under several resource groups:
// one page for each resource group the acting user may read, and the groups it may not in
// Failed.
type StorageVolumeLists = query.Partial[entity.ResourceGroupID, resourcegroup.StorageVolumeList]

// StorageVolumeStore runs the operations of the relation of resource groups and storage
// volumes. The relation writes no permission graph edge. Get it with Store.StorageVolumes.
type StorageVolumeStore struct {
	s        *Store
	searcher *search.Searcher[resourcegroup.StorageVolumeRelation]
}

func newStorageVolumeStore(s *Store) (*StorageVolumeStore, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.ResourceGroupStorageVolumeRelations,
		Entity: resourcegroup.Type(),
		Key:    []schema.AnyCol{schema.ResourceGroupStorageVolumeRelationsResourceGroupID, schema.ResourceGroupStorageVolumeRelationsStorageVolumeID},
	})
	if err != nil {
		return nil, err
	}
	return &StorageVolumeStore{s: s, searcher: search.New(spec, storageVolumeScanner{})}, nil
}

// Link relates one resource group and one storage volume. The permission is asked of both
// ends. A pair that is related already is a conflict, and so is a second default volume of
// the group. A resource group or a storage volume that does not exist is not found.
func (v *StorageVolumeStore) Link(ctx context.Context, in resourcegroup.StorageVolumeLinkInput) (resourcegroup.StorageVolumeRelation, error) {
	return pipeline.Write(ctx, v.s.std.Pipeline, volumeLink{v: v, in: in})
}

// Unlink unrelates one resource group and one storage volume and answers the relation it
// removed. The permission and the failures are those of Link, and a pair that is not related
// is not found.
func (v *StorageVolumeStore) Unlink(ctx context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	return pipeline.Write(ctx, v.s.std.Pipeline, volumeUnlink{v: v, pair: p})
}

// Update changes the default mark of a relation and answers the relation. A second default
// volume of the group is a conflict, and a pair that is not related is not found.
func (v *StorageVolumeStore) Update(ctx context.Context, in resourcegroup.StorageVolumeUpdateInput) (resourcegroup.StorageVolumeRelation, error) {
	return pipeline.Write(ctx, v.s.std.Pipeline, volumeUpdate{v: v, pair: in.StorageVolumePair, isDefault: in.IsDefault, op: resourcegroup.UpdateStorageVolumeOperation()})
}

// Enable lets the resource group use the storage volume and answers the relation. A pair that
// is not related is not found.
func (v *StorageVolumeStore) Enable(ctx context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	on := true
	return pipeline.Write(ctx, v.s.std.Pipeline, volumeUpdate{v: v, pair: p, enabled: &on, op: resourcegroup.EnableStorageVolumeOperation()})
}

// Disable stops the resource group from using the storage volume and answers the relation. A
// pair that is not related is not found.
func (v *StorageVolumeStore) Disable(ctx context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	off := false
	return pipeline.Write(ctx, v.s.std.Pipeline, volumeUpdate{v: v, pair: p, enabled: &off, op: resourcegroup.DisableStorageVolumeOperation()})
}

func notRelatedVolume(code errcode.Operation) error {
	return errcode.NewEntity(resourcegroup.Type(), code, errcode.NotFound).WithMsg("the storage volume is not related to the resource group")
}

// checkEnds answers not found for a resource group or a storage volume that does not exist.
func (v *StorageVolumeStore) checkEnds(ctx context.Context, tx pgx.Tx, code errcode.Operation, p resourcegroup.StorageVolumePair) error {
	groups, err := v.s.q.ExistingResourceGroups(ctx, tx, []uuid.UUID{p.ResourceGroupID.UUID()})
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), code)
	}
	if len(groups) == 0 {
		return errcode.NewEntity(resourcegroup.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("resource group %s does not exist", p.ResourceGroupID))
	}
	volumes, err := v.s.q.ExistingStorageVolumes(ctx, tx, []uuid.UUID{p.StorageVolumeID.UUID()})
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), code)
	}
	if len(volumes) == 0 {
		return errcode.NewEntity(resourcegroup.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("storage volume %s does not exist", p.StorageVolumeID))
	}
	return nil
}

func (v *StorageVolumeStore) get(ctx context.Context, tx pgx.Tx, code errcode.Operation, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	row, found, err := db.Optional(v.s.q.GetResourceGroupStorageVolumeRelation(ctx, tx, sqlgen.GetResourceGroupStorageVolumeRelationParams{
		ResourceGroupID: p.ResourceGroupID, StorageVolumeID: p.StorageVolumeID,
	}))
	if err != nil {
		return resourcegroup.StorageVolumeRelation{}, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if !found {
		return resourcegroup.StorageVolumeRelation{}, notRelatedVolume(code)
	}
	return resourcegroup.StorageVolumeRelation{StorageVolumePair: p, Enabled: row.Enabled, IsDefault: row.IsDefault}, nil
}

// volumeLink is the write of StorageVolumeStore.Link.
type volumeLink struct {
	v  *StorageVolumeStore
	in resourcegroup.StorageVolumeLinkInput
}

func (w volumeLink) Requirement() rbac.Requirement {
	ends := w.in.Ends()
	return rbac.RelationRequirement{Op: resourcegroup.LinkStorageVolumeOperation(), Ends: ends[:]}
}

func (w volumeLink) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.StorageVolumeRelation, error) {
	code := resourcegroup.LinkStorageVolumeOperation().CodeOperation
	if err := w.v.checkEnds(ctx, tx, code, w.in.StorageVolumePair); err != nil {
		return resourcegroup.StorageVolumeRelation{}, err
	}
	isDefault := w.in.IsDefault != nil && *w.in.IsDefault
	n, err := w.v.s.q.InsertResourceGroupStorageVolumeRelation(ctx, tx, sqlgen.InsertResourceGroupStorageVolumeRelationParams{
		ResourceGroupID: w.in.ResourceGroupID, StorageVolumeID: w.in.StorageVolumeID, IsDefault: isDefault,
	})
	if err != nil {
		return resourcegroup.StorageVolumeRelation{}, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if n != 1 {
		return resourcegroup.StorageVolumeRelation{}, errcode.NewEntity(resourcegroup.Type(), code, errcode.Conflict).WithMsg("the storage volume is related to the resource group already")
	}
	return w.v.get(ctx, tx, code, w.in.StorageVolumePair)
}

// volumeUnlink is the write of StorageVolumeStore.Unlink.
type volumeUnlink struct {
	v    *StorageVolumeStore
	pair resourcegroup.StorageVolumePair
}

func (w volumeUnlink) Requirement() rbac.Requirement {
	ends := w.pair.Ends()
	return rbac.RelationRequirement{Op: resourcegroup.UnlinkStorageVolumeOperation(), Ends: ends[:]}
}

func (w volumeUnlink) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.StorageVolumeRelation, error) {
	code := resourcegroup.UnlinkStorageVolumeOperation().CodeOperation
	cur, err := w.v.get(ctx, tx, code, w.pair)
	if err != nil {
		return cur, err
	}
	if _, err := w.v.s.q.DeleteResourceGroupStorageVolumeRelation(ctx, tx, sqlgen.DeleteResourceGroupStorageVolumeRelationParams{
		ResourceGroupID: w.pair.ResourceGroupID, StorageVolumeID: w.pair.StorageVolumeID,
	}); err != nil {
		return cur, db.TranslateError(err, resourcegroup.Type(), code)
	}
	return cur, nil
}

// volumeUpdate is the write of StorageVolumeStore.Update, Enable and Disable.
type volumeUpdate struct {
	v         *StorageVolumeStore
	pair      resourcegroup.StorageVolumePair
	isDefault *bool
	enabled   *bool
	op        rbac.RelationOp
}

func (w volumeUpdate) Requirement() rbac.Requirement {
	ends := w.pair.Ends()
	return rbac.RelationRequirement{Op: w.op, Ends: ends[:]}
}

func (w volumeUpdate) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.StorageVolumeRelation, error) {
	code := w.op.CodeOperation
	row, found, err := db.Optional(w.v.s.q.UpdateResourceGroupStorageVolumeRelation(ctx, tx, sqlgen.UpdateResourceGroupStorageVolumeRelationParams{
		IsDefault: optBool(w.isDefault), Enabled: optBool(w.enabled),
		ResourceGroupID: w.pair.ResourceGroupID, StorageVolumeID: w.pair.StorageVolumeID,
	}))
	if err != nil {
		return resourcegroup.StorageVolumeRelation{}, db.TranslateError(err, resourcegroup.Type(), code)
	}
	if !found {
		return resourcegroup.StorageVolumeRelation{}, notRelatedVolume(code)
	}
	return resourcegroup.StorageVolumeRelation{StorageVolumePair: w.pair, Enabled: row.Enabled, IsDefault: row.IsDefault}, nil
}

func optBool(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

// BulkGet reads the relation of each pair named. The permission is asked of both ends of each
// pair, and a pair with a refused end, or that is not related, is in Failed with Forbidden or
// NotFound. It reads from the primary and records no audit entry.
func (v *StorageVolumeStore) BulkGet(ctx context.Context, items []resourcegroup.StorageVolumePair) (StorageVolumeRelations, error) {
	return pipeline.ReadBulk(ctx, v.s.std.Pipeline, volumeBulkGet{v: v, items: items})
}

// volumeBulkGet is the read of StorageVolumeStore.BulkGet.
type volumeBulkGet struct {
	v     *StorageVolumeStore
	items []resourcegroup.StorageVolumePair
}

func (volumeBulkGet) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: resourcegroup.BulkGetStorageVolumesOperation(), Kind: rbac.BulkRelations}
}

func (volumeBulkGet) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (b volumeBulkGet) Items() []resourcegroup.StorageVolumePair { return b.items }

func (volumeBulkGet) Targets(item resourcegroup.StorageVolumePair) []entity.RuntimeID {
	ends := item.Ends()
	return ends[:]
}

func (b volumeBulkGet) Read(ctx context.Context, tx pgx.Tx, item resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error) {
	return b.v.get(ctx, tx, resourcegroup.BulkGetStorageVolumesOperation().CodeOperation, item)
}

// GlobalSearch searches the relations of the whole table (a superadmin or a monitor). The
// order is the resource group id, then the storage volume id. It reads from the standby when
// the standby replayed the write positions of the request and records no audit entry.
func (v *StorageVolumeStore) GlobalSearch(ctx context.Context, in resourcegroup.StorageVolumeSearchInput) (query.Result[resourcegroup.StorageVolumeRelation], error) {
	return standard.GlobalSearch(ctx, v.s.std, volumeRows{v: v}, in)
}

// volumeRows is the relation table as standard.GlobalSearch sees it.
type volumeRows struct{ v *StorageVolumeStore }

func (volumeRows) SearchOp() rbac.GlobalOp { return resourcegroup.SearchStorageVolumesOperation() }

func (r volumeRows) Searcher() *search.Searcher[resourcegroup.StorageVolumeRelation] {
	return r.v.searcher
}

func (volumeRows) SearchQuery(in resourcegroup.StorageVolumeSearchInput) (search.Query, error) {
	return search.Query{Where: volumeFilterCond(in.Filter), Page: in.Page, Columns: volumeColumns(), Skip: in.Skip}, nil
}

func volumeColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ResourceGroupStorageVolumeRelationsResourceGroupID,
		schema.ResourceGroupStorageVolumeRelationsStorageVolumeID,
		schema.ResourceGroupStorageVolumeRelationsEnabled,
		schema.ResourceGroupStorageVolumeRelationsIsDefault,
	}
}

// List reads one page of the relations under each resource group of in.ResourceGroups in one
// statement: the filter, the page and the skip apply to each group on its own. The permission
// is asked of each resource group (READ), and a group the acting user may not read is in
// Failed with Forbidden. A relation whose storage volume the acting user may not read is left
// out before the page is cut. The order is the storage volume id.
func (v *StorageVolumeStore) List(ctx context.Context, in resourcegroup.StorageVolumeListInput) (StorageVolumeLists, error) {
	return pipeline.ReadNested(ctx, v.s.std.Pipeline, volumeListRead{v: v, in: in})
}

// volumeListRead is the read of StorageVolumeStore.List.
type volumeListRead struct {
	v  *StorageVolumeStore
	in resourcegroup.StorageVolumeListInput
}

func (volumeListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: resourcegroup.ListStorageVolumesOperation()}
}

func (volumeListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (l volumeListRead) Parents() []entity.ResourceGroupID { return l.in.ResourceGroups }

func (l volumeListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ResourceGroupID) ([]entity.RuntimeID, error) {
	only, except := narrowing(l.in.Filter.StorageVolumeID)
	related, err := l.v.s.q.ListStorageVolumesOfResourceGroups(ctx, tx, sqlgen.ListStorageVolumesOfResourceGroupsParams{
		ResourceGroupIds: uuids(parents), Included: only, Excluded: except,
	})
	if err != nil {
		return nil, db.TranslateError(err, resourcegroup.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(related))
	for i, id := range related {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (l volumeListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ResourceGroupID, readable pipeline.Readable) ([]resourcegroup.StorageVolumeList, error) {
	where := volumeFilterCond(l.in.Filter)
	if !readable.All {
		ids := make([]entity.StorageVolumeID, 0, len(readable.IDs))
		for _, rt := range readable.IDs {
			id, err := entity.As[entity.StorageVolumeKind](rt)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		where = search.And(where, search.In(schema.ResourceGroupStorageVolumeRelationsStorageVolumeID, ids))
	}
	pages, err := search.Partitioned(ctx, l.v.searcher, tx, search.Partition[resourcegroup.StorageVolumeRelation, entity.ResourceGroupID]{
		Parents:   parents,
		Column:    schema.ResourceGroupStorageVolumeRelationsResourceGroupID,
		Query:     search.Query{Where: where, Page: l.in.Page, Columns: volumeColumns(), Skip: l.in.Skip},
		ParentKey: volumeGroup{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]resourcegroup.StorageVolumeList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[resourcegroup.StorageVolumeRelation]{Items: []resourcegroup.StorageVolumeRelation{}}
		}
		out[i] = resourcegroup.StorageVolumeList{ResourceGroupID: p, Page: page}
	}
	return out, nil
}

// storageVolumeScanner reads a row of the relation table.
type storageVolumeScanner struct{}

func (storageVolumeScanner) Scan(r search.Row) (resourcegroup.StorageVolumeRelation, error) {
	var rel resourcegroup.StorageVolumeRelation
	err := r.Scan(&rel.ResourceGroupID, &rel.StorageVolumeID, &rel.Enabled, &rel.IsDefault)
	return rel, err
}

// volumeGroup names the resource group of a relation row of a partitioned search.
type volumeGroup struct{}

func (volumeGroup) ParentOf(r resourcegroup.StorageVolumeRelation) entity.ResourceGroupID {
	return r.ResourceGroupID
}

// volumeFilterCond turns a filter of the relations into a condition: the conditions that are
// set apply together.
func volumeFilterCond(f resourcegroup.StorageVolumeFilter) search.Cond {
	var cs []search.Cond
	if f.ResourceGroupID != nil {
		cs = append(cs, uuidCond(schema.ResourceGroupStorageVolumeRelationsResourceGroupID, *f.ResourceGroupID))
	}
	if f.StorageVolumeID != nil {
		cs = append(cs, uuidCond(schema.ResourceGroupStorageVolumeRelationsStorageVolumeID, *f.StorageVolumeID))
	}
	if f.Enabled != nil {
		cs = append(cs, search.Eq(schema.ResourceGroupStorageVolumeRelationsEnabled, *f.Enabled))
	}
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.ResourceGroupStorageVolumeRelationsIsDefault, *f.IsDefault))
	}
	if f.And != nil {
		cs = append(cs, search.And(volumeFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(volumeFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(volumeFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func volumeFilterConds(fs []resourcegroup.StorageVolumeFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = volumeFilterCond(f)
	}
	return out
}
