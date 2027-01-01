package vfolderstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// vfolderRows is the vfolders table as the standard operations see it: standard.Edit,
// standard.BulkRows, standard.Searchable and standard.Filler.
type vfolderRows struct {
	s *Store
}

func (vfolderRows) Type() entity.Type { return vfolder.Type() }

func (vfolderRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   vfolder.GetOperation(),
		Update:                vfolder.UpdateOperation(),
		SoftDelete:            vfolder.SoftDeleteOperation(),
		Restore:               vfolder.RestoreOperation(),
		Purge:                 vfolder.PurgeOperation(),
		BulkGet:               vfolder.BulkGetOperation(),
		PartialBulkUpdate:     vfolder.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: vfolder.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    vfolder.PartialBulkRestoreOperation(),
		PartialBulkPurge:      vfolder.PartialBulkPurgeOperation(),
	}
}

func (vfolderRows) ValidateIDs(op errcode.Operation, ids []entity.VFolderID) error {
	return vfolder.ValidateBulkIDs(op, ids)
}

func (r vfolderRows) Read(ctx context.Context, tx pgx.Tx, id entity.VFolderID, op errcode.Operation) (vfolder.VFolder, error) {
	got, err := r.s.q.GetVFolder(ctx, tx, id)
	if err != nil {
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), op)
	}
	items := []vfolder.VFolder{toVFolder(got)}
	if err := r.Fill(ctx, tx, items); err != nil {
		return vfolder.VFolder{}, err
	}
	return items[0], nil
}

// ReadMany reads the vfolders of ids and fills them together.
func (r vfolderRows) ReadMany(ctx context.Context, tx pgx.Tx, ids []entity.VFolderID, op errcode.Operation) (map[entity.VFolderID]vfolder.VFolder, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	got, err := r.s.q.GetVFolders(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, vfolder.Type(), op)
	}
	items := make([]vfolder.VFolder, len(got))
	for i, v := range got {
		items[i] = toVFolder(sqlgen.GetVFolderRow(v))
	}
	if err := r.Fill(ctx, tx, items); err != nil {
		return nil, err
	}
	out := make(map[entity.VFolderID]vfolder.VFolder, len(items))
	for _, v := range items {
		out[v.ID] = v
	}
	return out, nil
}

func (vfolderRows) Updatable(cur vfolder.VFolder) error { return vfolder.CheckUpdatable(cur.State) }

func (r vfolderRows) UpdateRow(id entity.VFolderID, in vfolder.UpdateInput) row.Updater[vfolder.VFolder] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (vfolderRows) SearchOp() rbac.GlobalOp { return vfolder.SearchOperation() }

func (r vfolderRows) Searcher() *search.Searcher[vfolder.VFolder] { return r.s.searcher }

func (r vfolderRows) SearchQuery(in vfolder.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill sets the permissions, the mount permission, the owner fields and the quota scope usage
// on the items.
func (r vfolderRows) Fill(ctx context.Context, tx pgx.Tx, items []vfolder.VFolder) error {
	return r.s.fill(ctx, tx, items)
}

// fill sets Permissions to the bits the acting user holds on each vfolder, and MountPermission
// to the mount level: NONE without READ, READ_WRITE for the owner of a personal project, the
// mount policy of the user, then the default mount permission. A request with no acting user
// holds nothing and its items have no owner fields. The owner fields are the email, the project
// name and the project type of the owner, read with the mount context, as is the quota scope
// usage, which only a user who may read the project of the vfolder gets.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []vfolder.VFolder) error {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok || len(items) == 0 {
		return nil
	}
	runtime := make([]entity.RuntimeID, len(items))
	ids := make([]uuid.UUID, len(items))
	for i, v := range items {
		runtime[i], ids[i] = v.ID.Runtime(), v.ID.UUID()
	}
	owned, err := s.reader.Owned(ctx, tx, actor, runtime)
	if err != nil {
		return err
	}
	rows, err := s.q.MountContext(ctx, tx, sqlgen.MountContextParams{UserID: &actor.ID, Ids: ids})
	if err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Read)
	}
	byID := make(map[entity.VFolderID]sqlgen.MountContextRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	for i := range items {
		items[i].Permissions = owned[items[i].ID.Runtime()]
		items[i].MountPermission = mountLevel(items[i], byID[items[i].ID])
		setOwner(&items[i], byID[items[i].ID])
	}
	return s.fillQuotaScopeUsage(ctx, tx, items, byID)
}

// fillQuotaScopeUsage sets QuotaScopeUsage from the rows of MountContext on the items whose
// project the acting user may read. It decides all the projects in one call.
func (s *Store) fillQuotaScopeUsage(ctx context.Context, tx pgx.Tx, items []vfolder.VFolder, byID map[entity.VFolderID]sqlgen.MountContextRow) error {
	var projects []entity.RuntimeID
	for _, v := range items {
		if c := byID[v.ID]; c.QuotaScopeUsedBytes.Valid && c.UsageComputedAt.Valid {
			projects = append(projects, v.ProjectID.Runtime())
		}
	}
	if len(projects) == 0 {
		return nil
	}
	decision, err := s.gate.Bulk(ctx, tx, project.BulkGetOperation(), projects)
	if err != nil {
		return err
	}
	readable := make(map[entity.RuntimeID]bool, len(decision.Allowed))
	for _, id := range decision.Allowed {
		readable[id] = true
	}
	for i := range items {
		c := byID[items[i].ID]
		if readable[items[i].ProjectID.Runtime()] && c.QuotaScopeUsedBytes.Valid && c.UsageComputedAt.Valid {
			items[i].QuotaScopeUsage = &vfolder.QuotaScopeUsage{UsedBytes: c.QuotaScopeUsedBytes.Int64, ComputedAt: c.UsageComputedAt.Time}
		}
	}
	return nil
}

// setOwner sets the owner fields from the row of MountContext.
func setOwner(v *vfolder.VFolder, c sqlgen.MountContextRow) {
	if c.OwnerUserEmail.Valid {
		v.OwnerUserEmail = &c.OwnerUserEmail.String
	}
	if c.OwnerProjectName.Valid {
		v.OwnerProjectName = &c.OwnerProjectName.String
	}
	if c.OwnerProjectType != "" {
		v.OwnerProjectType = &c.OwnerProjectType
	}
}

func mountLevel(v vfolder.VFolder, c sqlgen.MountContextRow) vfolder.MountPermission {
	access := vfolder.MountAccess{
		Readable: v.Permissions.Covers(rbac.PermissionRead), PersonalOwner: c.PersonalOwner, Default: v.DefaultMountPermission,
	}
	if c.Policy.Valid {
		policy := vfolder.MountPermission(c.Policy.String)
		access.Policy = &policy
	}
	return access.Level()
}

// updateSpec is the row.Updater of the fields a user edits. A vfolder that is not ready or
// failed is a conflict.
type updateSpec struct {
	s  *Store
	id entity.VFolderID
	in vfolder.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[vfolder.VFolder], error) {
	locked, found, err := db.Optional(u.s.q.LockVFolder(ctx, tx, u.id))
	if err != nil {
		return row.Updated[vfolder.VFolder]{}, db.TranslateError(err, vfolder.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[vfolder.VFolder]{}, nil
	}
	if err := vfolder.CheckUpdatable(lifecycle.State(locked.State)); err != nil {
		return row.Updated[vfolder.VFolder]{}, err
	}
	p := sqlgen.UpdateVFolderParams{ID: u.id}
	if v, ok := u.in.Name.Get(); ok {
		p.Name.String, p.Name.Valid = v, true
	}
	if v, ok := u.in.Cloneable.Get(); ok {
		p.Cloneable.Bool, p.Cloneable.Valid = v, true
	}
	if v, ok := u.in.DefaultMountPermission.Get(); ok {
		if err := u.checkModelStore(ctx, tx, v); err != nil {
			return row.Updated[vfolder.VFolder]{}, err
		}
		p.DefaultMountPermission.String, p.DefaultMountPermission.Valid = string(v), true
	}
	r, err := u.s.q.UpdateVFolder(ctx, tx, p)
	if err != nil {
		return row.Updated[vfolder.VFolder]{}, db.TranslateError(err, vfolder.Type(), errcode.Update)
	}
	items := []vfolder.VFolder{toVFolder(sqlgen.GetVFolderRow(r))}
	if err := u.s.fill(ctx, tx, items); err != nil {
		return row.Updated[vfolder.VFolder]{}, err
	}
	return row.Updated[vfolder.VFolder]{Value: items[0], Change: row.Changed}, nil
}

// checkModelStore rejects a default mount permission other than READ_ONLY on a vfolder of the
// model store project.
func (u updateSpec) checkModelStore(ctx context.Context, tx pgx.Tx, p vfolder.MountPermission) error {
	proj, err := u.s.q.ProjectOfVFolder(ctx, tx, u.id)
	if err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Update)
	}
	if proj.Type == projectTypeModelStore && p != vfolder.MountReadOnly {
		return vfolder.ErrModelStoreUsage(errcode.Update)
	}
	return nil
}

func (updateSpec) Guards() []row.Guard { return nil }
