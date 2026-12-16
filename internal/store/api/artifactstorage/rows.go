package artifactstoragestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// storageRows is the artifact_storages table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate and standard.Searchable. The table has no state, so it has
// no soft delete, restore or purge request.
type storageRows struct {
	s *Store
}

func (storageRows) Type() entity.Type { return artifactstorage.Type() }

func (storageRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               artifactstorage.GetOperation(),
		Update:            artifactstorage.UpdateOperation(),
		Purge:             artifactstorage.PurgeOperation(),
		BulkGet:           artifactstorage.BulkGetOperation(),
		PartialBulkUpdate: artifactstorage.PartialBulkUpdateOperation(),
		PartialBulkPurge:  artifactstorage.PartialBulkPurgeOperation(),
	}
}

func (storageRows) ValidateIDs(op errcode.Operation, ids []entity.ArtifactStorageID) error {
	return artifactstorage.ValidateBulkIDs(op, ids)
}

func (r storageRows) Read(ctx context.Context, tx pgx.Tx, id entity.ArtifactStorageID, op errcode.Operation) (artifactstorage.Storage, error) {
	got, err := r.s.q.GetArtifactStorage(ctx, tx, id)
	if err != nil {
		return artifactstorage.Storage{}, db.TranslateError(err, artifactstorage.Type(), op)
	}
	return toStorage(got)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r storageRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ArtifactStorageID, op errcode.Operation) (artifactstorage.Storage, error) {
	got, err := r.s.q.LockArtifactStorage(ctx, tx, id)
	if err != nil {
		return artifactstorage.Storage{}, db.TranslateError(err, artifactstorage.Type(), op)
	}
	return toStorage(got)
}

func (r storageRows) PurgeRow(id entity.ArtifactStorageID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (storageRows) Updatable(artifactstorage.Storage) error { return nil }

func (r storageRows) UpdateRow(id entity.ArtifactStorageID, in artifactstorage.UpdateInput) row.Updater[artifactstorage.Storage] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (storageRows) SearchOp() rbac.GlobalOp { return artifactstorage.SearchOperation() }

func (r storageRows) Searcher() *search.Searcher[artifactstorage.Storage] { return r.s.searcher }

func (r storageRows) SearchQuery(in artifactstorage.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (s *Store) searchQuery(in artifactstorage.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.filterCond(in.Filter), Order: order, Page: in.Page, Columns: storageColumns(), Skip: in.Skip}, nil
}
