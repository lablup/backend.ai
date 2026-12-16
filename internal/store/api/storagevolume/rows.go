package storagevolumestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// volumeRows is the storage_volumes table as the standard operations see it: standard.Lifetime,
// standard.Edit and standard.Searchable. The table has no desired state, so no purge request:
// RequestPurgeRow is not reachable because Ops names no purge.
type volumeRows struct {
	s *Store
}

func (volumeRows) Type() entity.Type { return storagevolume.Type() }

func (volumeRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   storagevolume.GetOperation(),
		Update:                storagevolume.UpdateOperation(),
		SoftDelete:            storagevolume.SoftDeleteOperation(),
		Restore:               storagevolume.RestoreOperation(),
		BulkGet:               storagevolume.BulkGetOperation(),
		PartialBulkUpdate:     storagevolume.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: storagevolume.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    storagevolume.PartialBulkRestoreOperation(),
	}
}

func (volumeRows) ValidateIDs(op errcode.Operation, ids []entity.StorageVolumeID) error {
	return storagevolume.ValidateBulkIDs(op, ids)
}

func (r volumeRows) Read(ctx context.Context, tx pgx.Tx, id entity.StorageVolumeID, op errcode.Operation) (storagevolume.Volume, error) {
	return r.s.get(ctx, tx, id, op)
}

func (s *Store) get(ctx context.Context, tx pgx.Tx, id entity.StorageVolumeID, op errcode.Operation) (storagevolume.Volume, error) {
	got, err := s.q.GetStorageVolume(ctx, tx, id)
	if err != nil {
		return storagevolume.Volume{}, db.TranslateError(err, storagevolume.Type(), op)
	}
	return toVolume(got), nil
}

func (volumeRows) Updatable(storagevolume.Volume) error { return nil }

func (r volumeRows) UpdateRow(id entity.StorageVolumeID, in storagevolume.UpdateInput) row.Updater[storagevolume.Volume] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r volumeRows) SoftDeleteRow(id entity.StorageVolumeID) row.Updater[storagevolume.Volume] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.SoftDelete, toDeleted: true}
}

func (r volumeRows) RestoreRow(id entity.StorageVolumeID) row.Updater[storagevolume.Volume] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Restore}
}

func (volumeRows) RequestPurgeRow(entity.StorageVolumeID) row.PurgeRequester[storagevolume.Volume] {
	return noPurgeSpec{}
}

func (volumeRows) SearchOp() rbac.GlobalOp { return storagevolume.SearchOperation() }

func (r volumeRows) Searcher() *search.Searcher[storagevolume.Volume] { return r.s.searcher }

func (r volumeRows) SearchQuery(in storagevolume.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (s *Store) searchQuery(in storagevolume.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: volumeColumns(), Skip: in.Skip}, nil
}
