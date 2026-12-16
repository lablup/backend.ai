package storageprofilestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// storageProfileRows is the storage_profiles table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate and standard.Searchable. The table has no
// state, so it has no soft delete, restore or purge request.
type storageProfileRows struct {
	s *Store
}

func (storageProfileRows) Type() entity.Type { return storageprofile.Type() }

func (storageProfileRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               storageprofile.GetOperation(),
		Update:            storageprofile.UpdateOperation(),
		Purge:             storageprofile.PurgeOperation(),
		BulkGet:           storageprofile.BulkGetOperation(),
		PartialBulkUpdate: storageprofile.PartialBulkUpdateOperation(),
		PartialBulkPurge:  storageprofile.PartialBulkPurgeOperation(),
	}
}

func (storageProfileRows) ValidateIDs(op errcode.Operation, ids []entity.StorageProfileID) error {
	return storageprofile.ValidateBulkIDs(op, ids)
}

func (r storageProfileRows) Read(ctx context.Context, tx pgx.Tx, id entity.StorageProfileID, op errcode.Operation) (storageprofile.StorageProfile, error) {
	got, err := r.s.q.GetStorageProfile(ctx, tx, id)
	if err != nil {
		return storageprofile.StorageProfile{}, db.TranslateError(err, storageprofile.Type(), op)
	}
	return toStorageProfile(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r storageProfileRows) Lock(ctx context.Context, tx pgx.Tx, id entity.StorageProfileID, op errcode.Operation) (storageprofile.StorageProfile, error) {
	got, err := r.s.q.LockStorageProfile(ctx, tx, id)
	if err != nil {
		return storageprofile.StorageProfile{}, db.TranslateError(err, storageprofile.Type(), op)
	}
	return toStorageProfile(got), nil
}

func (r storageProfileRows) PurgeRow(id entity.StorageProfileID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (storageProfileRows) Updatable(storageprofile.StorageProfile) error { return nil }

func (r storageProfileRows) UpdateRow(id entity.StorageProfileID, in storageprofile.UpdateInput) row.Updater[storageprofile.StorageProfile] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (storageProfileRows) SearchOp() rbac.GlobalOp { return storageprofile.SearchOperation() }

func (r storageProfileRows) Searcher() *search.Searcher[storageprofile.StorageProfile] {
	return r.s.searcher
}

func (r storageProfileRows) SearchQuery(in storageprofile.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
