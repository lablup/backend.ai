package storagepolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// storagePolicyRows is the storage_policies table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate and standard.Searchable. The table has no
// state, so it has no soft delete, restore or purge request.
type storagePolicyRows struct {
	s *Store
}

func (storagePolicyRows) Type() entity.Type { return storagepolicy.Type() }

func (storagePolicyRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               storagepolicy.GetOperation(),
		Update:            storagepolicy.UpdateOperation(),
		Purge:             storagepolicy.PurgeOperation(),
		BulkGet:           storagepolicy.BulkGetOperation(),
		PartialBulkUpdate: storagepolicy.PartialBulkUpdateOperation(),
		PartialBulkPurge:  storagepolicy.PartialBulkPurgeOperation(),
	}
}

func (storagePolicyRows) ValidateIDs(op errcode.Operation, ids []entity.StoragePolicyID) error {
	return storagepolicy.ValidateBulkIDs(op, ids)
}

func (r storagePolicyRows) Read(ctx context.Context, tx pgx.Tx, id entity.StoragePolicyID, op errcode.Operation) (storagepolicy.StoragePolicy, error) {
	got, err := r.s.q.GetStoragePolicy(ctx, tx, id)
	if err != nil {
		return storagepolicy.StoragePolicy{}, db.TranslateError(err, storagepolicy.Type(), op)
	}
	return toStoragePolicy(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r storagePolicyRows) Lock(ctx context.Context, tx pgx.Tx, id entity.StoragePolicyID, op errcode.Operation) (storagepolicy.StoragePolicy, error) {
	got, err := r.s.q.LockStoragePolicy(ctx, tx, id)
	if err != nil {
		return storagepolicy.StoragePolicy{}, db.TranslateError(err, storagepolicy.Type(), op)
	}
	return toStoragePolicy(sqlgen.GetStoragePolicyRow(got)), nil
}

func (r storagePolicyRows) PurgeRow(id entity.StoragePolicyID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (storagePolicyRows) Updatable(storagepolicy.StoragePolicy) error { return nil }

func (r storagePolicyRows) UpdateRow(id entity.StoragePolicyID, in storagepolicy.UpdateInput) row.Updater[storagepolicy.StoragePolicy] {
	return updateSpec{q: r.s.q, id: id, in: in, cleared: new([]entity.RuntimeID)}
}

func (storagePolicyRows) SearchOp() rbac.GlobalOp { return storagepolicy.SearchOperation() }

func (r storagePolicyRows) Searcher() *search.Searcher[storagepolicy.StoragePolicy] {
	return r.s.searcher
}

func (r storagePolicyRows) SearchQuery(in storagepolicy.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
