package vfolderautomountstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// autoMountRows is the vfolder_auto_mounts table as the standard operations see it:
// standard.Edit and standard.Searchable.
type autoMountRows struct {
	s *Store
}

func (autoMountRows) Type() entity.Type { return vfolderautomount.Type() }

func (autoMountRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   vfolderautomount.GetOperation(),
		Update:                vfolderautomount.UpdateOperation(),
		SoftDelete:            vfolderautomount.SoftDeleteOperation(),
		Restore:               vfolderautomount.RestoreOperation(),
		Purge:                 vfolderautomount.PurgeOperation(),
		BulkGet:               vfolderautomount.BulkGetOperation(),
		PartialBulkUpdate:     vfolderautomount.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: vfolderautomount.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    vfolderautomount.PartialBulkRestoreOperation(),
		PartialBulkPurge:      vfolderautomount.PartialBulkPurgeOperation(),
	}
}

func (autoMountRows) ValidateIDs(op errcode.Operation, ids []entity.VFolderAutoMountID) error {
	return vfolderautomount.ValidateBulkIDs(op, ids)
}

func (r autoMountRows) Read(ctx context.Context, tx pgx.Tx, id entity.VFolderAutoMountID, op errcode.Operation) (vfolderautomount.AutoMount, error) {
	got, err := r.s.q.GetVFolderAutoMount(ctx, tx, id)
	if err != nil {
		return vfolderautomount.AutoMount{}, db.TranslateError(err, vfolderautomount.Type(), op)
	}
	return toAutoMount(got), nil
}

func (autoMountRows) Updatable(cur vfolderautomount.AutoMount) error {
	return vfolderautomount.CheckUpdatable(cur.State)
}

func (r autoMountRows) UpdateRow(id entity.VFolderAutoMountID, in vfolderautomount.UpdateInput) row.Updater[vfolderautomount.AutoMount] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (autoMountRows) SearchOp() rbac.GlobalOp { return vfolderautomount.SearchOperation() }

func (r autoMountRows) Searcher() *search.Searcher[vfolderautomount.AutoMount] { return r.s.searcher }

func (r autoMountRows) SearchQuery(in vfolderautomount.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
