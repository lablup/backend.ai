package storagenamespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// namespaceRows is the storage_namespaces table as the standard operations see it:
// standard.Rows, standard.Immediate and standard.Searchable. The table has no state and no
// update.
type namespaceRows struct {
	s *Store
}

func (namespaceRows) Type() entity.Type { return storagenamespace.Type() }

func (namespaceRows) Ops() standard.Ops {
	return standard.Ops{
		Get:              storagenamespace.GetOperation(),
		Purge:            storagenamespace.PurgeOperation(),
		BulkGet:          storagenamespace.BulkGetOperation(),
		PartialBulkPurge: storagenamespace.PartialBulkPurgeOperation(),
	}
}

func (namespaceRows) ValidateIDs(op errcode.Operation, ids []entity.StorageNamespaceID) error {
	return storagenamespace.ValidateBulkIDs(op, ids)
}

func (r namespaceRows) Read(ctx context.Context, tx pgx.Tx, id entity.StorageNamespaceID, op errcode.Operation) (storagenamespace.Namespace, error) {
	got, err := r.s.q.GetStorageNamespace(ctx, tx, id)
	if err != nil {
		return storagenamespace.Namespace{}, db.TranslateError(err, storagenamespace.Type(), op)
	}
	return toNamespace(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r namespaceRows) Lock(ctx context.Context, tx pgx.Tx, id entity.StorageNamespaceID, op errcode.Operation) (storagenamespace.Namespace, error) {
	got, err := r.s.q.LockStorageNamespace(ctx, tx, id)
	if err != nil {
		return storagenamespace.Namespace{}, db.TranslateError(err, storagenamespace.Type(), op)
	}
	return toNamespace(got), nil
}

func (r namespaceRows) PurgeRow(id entity.StorageNamespaceID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (namespaceRows) SearchOp() rbac.GlobalOp { return storagenamespace.SearchOperation() }

func (r namespaceRows) Searcher() *search.Searcher[storagenamespace.Namespace] { return r.s.searcher }

func (r namespaceRows) SearchQuery(in storagenamespace.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (s *Store) searchQuery(in storagenamespace.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: namespaceColumns(), Skip: in.Skip}, nil
}
