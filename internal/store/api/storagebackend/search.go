package storagebackendstore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Get returns a backend, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.StorageBackendID) (storagebackend.Backend, error) {
	return standard.Get(ctx, s.std, s.backends, id)
}

// BulkGet reads each backend of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.StorageBackendID) (query.Partial[entity.StorageBackendID, storagebackend.Backend], error) {
	return standard.BulkGet(ctx, s.std, s.backends, ids)
}

// GlobalSearch searches the backends of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request.
func (s *Store) GlobalSearch(ctx context.Context, in storagebackend.SearchInput) (query.Result[storagebackend.Backend], error) {
	return standard.GlobalSearch(ctx, s.std, s.backends, in)
}

// GetType returns a backend type, read from the primary.
func (s *Store) GetType(ctx context.Context, id entity.StorageBackendTypeID) (storagebackend.BackendType, error) {
	return standard.Get(ctx, s.std, s.types, id)
}

// BulkGetTypes reads each backend type of ids.
func (s *Store) BulkGetTypes(ctx context.Context, ids []entity.StorageBackendTypeID) (query.Partial[entity.StorageBackendTypeID, storagebackend.BackendType], error) {
	return standard.BulkGet(ctx, s.std, s.types, ids)
}

// SearchTypes searches the backend types of the whole table (a superadmin or a monitor).
func (s *Store) SearchTypes(ctx context.Context, in storagebackend.TypeSearchInput) (query.Result[storagebackend.BackendType], error) {
	return standard.GlobalSearch(ctx, s.std, s.types, in)
}

func backendFilterCond(f storagebackend.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.StorageBackendsID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.StorageBackendsName, *f.Name))
	}
	if f.StorageBackendTypeID != nil {
		cs = append(cs, rawCond(schema.StorageBackendsStorageBackendTypeID, *f.StorageBackendTypeID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.StorageBackendsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.StorageBackendsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(storagebackend.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, backendFilterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, backendFilterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, backendFilterCond)...)))
	}
	return search.And(cs...)
}

func typeFilterCond(f storagebackend.TypeFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, rawCond(schema.StorageBackendTypesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.StorageBackendTypesName, *f.Name))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.StorageBackendTypesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.StorageBackendTypesUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, typeFilterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, typeFilterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, typeFilterCond)...)))
	}
	return search.And(cs...)
}
