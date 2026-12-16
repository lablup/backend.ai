// Package storagebackendapi holds what the REST handler and the GraphQL resolvers of the
// storage backend and the storage backend type share: the operations they call and the errors
// of a request that breaks a rule the schema cannot state.
package storagebackendapi

import (
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"

	"context"
)

// Ops are the operations of the storage backend and of its type the API calls. A backend is
// declared by a service, so the API reads it only.
type Ops interface {
	capability.Getter[entity.StorageBackendID, storagebackend.Backend]
	capability.GlobalOffsetSearcher[storagebackend.SearchInput, storagebackend.Backend]
	GetType(ctx context.Context, id entity.StorageBackendTypeID) (storagebackend.BackendType, error)
	BulkGetTypes(ctx context.Context, ids []entity.StorageBackendTypeID) (query.Partial[entity.StorageBackendTypeID, storagebackend.BackendType], error)
	SearchTypes(ctx context.Context, in storagebackend.TypeSearchInput) (query.Result[storagebackend.BackendType], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(storagebackend.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidTypeFilter is InvalidFilter for the backend type.
func InvalidTypeFilter(msg string) error {
	return errcode.NewEntity(storagebackend.TypeType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
