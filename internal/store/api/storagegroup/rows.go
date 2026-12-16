package storagegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// storageGroupRows is the storage_groups table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate and standard.Searchable. The table has no
// state, so it has no soft delete, restore or purge request.
type storageGroupRows struct {
	s *Store
}

func (storageGroupRows) Type() entity.Type { return storagegroup.Type() }

func (storageGroupRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               storagegroup.GetOperation(),
		Update:            storagegroup.UpdateOperation(),
		Purge:             storagegroup.PurgeOperation(),
		BulkGet:           storagegroup.BulkGetOperation(),
		PartialBulkUpdate: storagegroup.PartialBulkUpdateOperation(),
		PartialBulkPurge:  storagegroup.PartialBulkPurgeOperation(),
	}
}

func (storageGroupRows) ValidateIDs(op errcode.Operation, ids []entity.StorageGroupID) error {
	return storagegroup.ValidateBulkIDs(op, ids)
}

func (r storageGroupRows) Read(ctx context.Context, tx pgx.Tx, id entity.StorageGroupID, op errcode.Operation) (storagegroup.StorageGroup, error) {
	got, err := r.s.q.GetStorageGroup(ctx, tx, id)
	if err != nil {
		return storagegroup.StorageGroup{}, db.TranslateError(err, storagegroup.Type(), op)
	}
	return toStorageGroup(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r storageGroupRows) Lock(ctx context.Context, tx pgx.Tx, id entity.StorageGroupID, op errcode.Operation) (storagegroup.StorageGroup, error) {
	got, err := r.s.q.LockStorageGroup(ctx, tx, id)
	if err != nil {
		return storagegroup.StorageGroup{}, db.TranslateError(err, storagegroup.Type(), op)
	}
	return toStorageGroup(got), nil
}

func (r storageGroupRows) PurgeRow(id entity.StorageGroupID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (storageGroupRows) Updatable(storagegroup.StorageGroup) error { return nil }

func (r storageGroupRows) UpdateRow(id entity.StorageGroupID, in storagegroup.UpdateInput) row.Updater[storagegroup.StorageGroup] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (storageGroupRows) SearchOp() rbac.GlobalOp { return storagegroup.SearchOperation() }

func (r storageGroupRows) Searcher() *search.Searcher[storagegroup.StorageGroup] {
	return r.s.searcher
}

func (r storageGroupRows) SearchQuery(in storagegroup.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
