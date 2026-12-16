package storagebackendstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// backendRows is the storage_backends table as the standard operations see it: standard.Rows
// and standard.Searchable. It has no write.
type backendRows struct {
	s *Store
}

func (backendRows) Type() entity.Type { return storagebackend.Type() }

func (backendRows) Ops() standard.Ops {
	return standard.Ops{Get: storagebackend.GetOperation(), BulkGet: storagebackend.BulkGetOperation()}
}

func (backendRows) ValidateIDs(_ errcode.Operation, ids []entity.StorageBackendID) error {
	return storagebackend.ValidateBulkIDs(storagebackend.Type(), ids)
}

func (r backendRows) Read(ctx context.Context, tx pgx.Tx, id entity.StorageBackendID, op errcode.Operation) (storagebackend.Backend, error) {
	got, err := r.s.q.GetStorageBackend(ctx, tx, id)
	if err != nil {
		return storagebackend.Backend{}, db.TranslateError(err, storagebackend.Type(), op)
	}
	return storagebackend.Backend{
		ID:                   got.ID,
		Name:                 got.Name,
		StorageBackendTypeID: entity.NewID[entity.StorageBackendTypeKind](got.StorageBackendTypeID),
		CreatedAt:            got.CreatedAt.Time,
		UpdatedAt:            got.UpdatedAt.Time,
	}, nil
}

func (backendRows) SearchOp() rbac.GlobalOp { return storagebackend.SearchOperation() }

func (r backendRows) Searcher() *search.Searcher[storagebackend.Backend] { return r.s.backendFind }

func (r backendRows) SearchQuery(in storagebackend.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.backendSpec, r.s.backendOrder, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: backendFilterCond(in.Filter), Order: order, Page: in.Page, Columns: backendColumns(), Skip: in.Skip}, nil
}

// typeRows is the storage_backend_types table as the standard operations see it.
type typeRows struct {
	s *Store
}

func (typeRows) Type() entity.Type { return storagebackend.TypeType() }

func (typeRows) Ops() standard.Ops {
	return standard.Ops{Get: storagebackend.GetTypeOperation(), BulkGet: storagebackend.BulkGetTypeOperation()}
}

func (typeRows) ValidateIDs(_ errcode.Operation, ids []entity.StorageBackendTypeID) error {
	return storagebackend.ValidateBulkIDs(storagebackend.TypeType(), ids)
}

func (r typeRows) Read(ctx context.Context, tx pgx.Tx, id entity.StorageBackendTypeID, op errcode.Operation) (storagebackend.BackendType, error) {
	got, err := r.s.q.GetStorageBackendType(ctx, tx, id.UUID())
	if err != nil {
		return storagebackend.BackendType{}, db.TranslateError(err, storagebackend.TypeType(), op)
	}
	caps := got.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return storagebackend.BackendType{
		ID:           entity.NewID[entity.StorageBackendTypeKind](got.ID),
		Name:         got.Name,
		Capabilities: caps,
		CreatedAt:    got.CreatedAt.Time,
		UpdatedAt:    got.UpdatedAt.Time,
	}, nil
}

func (typeRows) SearchOp() rbac.GlobalOp { return storagebackend.SearchTypeOperation() }

func (r typeRows) Searcher() *search.Searcher[storagebackend.BackendType] { return r.s.typeFind }

func (r typeRows) SearchQuery(in storagebackend.TypeSearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.typeSpec, r.s.typeOrder, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: typeFilterCond(in.Filter), Order: order, Page: in.Page, Columns: typeColumns(), Skip: in.Skip}, nil
}
