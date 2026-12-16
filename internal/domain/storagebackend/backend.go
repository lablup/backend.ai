// Package storagebackend holds the storage backend and the storage backend type as the
// layers exchange them, the operations the gate decides and the search filters. Both are
// read only: a service declares them.
package storagebackend

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxBulkItems is the number of ids a bulk get takes at most.
const MaxBulkItems = 100

// Backend is a storage backend.
type Backend struct {
	ID                   entity.StorageBackendID
	Name                 string
	StorageBackendTypeID entity.StorageBackendTypeID
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// BackendType is a storage backend type with the capabilities of its backends.
type BackendType struct {
	ID           entity.StorageBackendTypeID
	Name         string
	Capabilities []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a storage backend.
func Type() entity.Type { return entity.StorageBackendKind{}.Type() }

// TypeType is the entity type of a storage backend type.
func TypeType() entity.Type { return entity.StorageBackendTypeKind{}.Type() }

// ValidateBulkIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, each once.
func ValidateBulkIDs[I comparable](t entity.Type, ids []I) error {
	switch {
	case len(ids) == 0:
		return invalid(t, "no id is named")
	case len(ids) > MaxBulkItems:
		return invalid(t, fmt.Sprintf("%d ids are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[I]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(t, fmt.Sprintf("id %v is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(t entity.Type, msg string) error {
	return errcode.NewEntity(t, errcode.Read, errcode.InvalidInput).WithMsg(msg)
}

// Filter is the filter of a backend search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID             *query.UUIDFilter
	Name                 *query.StringFilter
	StorageBackendTypeID *query.UUIDFilter
	CreatedAt            *query.TimeFilter
	UpdatedAt            *query.TimeFilter
	Labels               *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// TypeFilter is the filter of a backend type search.
type TypeFilter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	And []TypeFilter
	Or  []TypeFilter
	Not []TypeFilter
}

// OrderField is a field the searches sort by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of the backend search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// TypeSearchInput is the input of the backend type search.
type TypeSearchInput struct {
	Filter TypeFilter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in TypeSearchInput) OffsetPage() query.Page { return in.Page }

// The operations of a storage backend and a storage backend type.

// GetOperation is the get of one backend.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(Type(), "get_storage_backend", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read of backends.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(Type(), "bulk_get_storage_backends", errcode.Read)}
}

// SearchOperation is the global search of backends.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(Type(), "search_storage_backends", errcode.Search)}
}

// GetTypeOperation is the get of one backend type.
func GetTypeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(TypeType(), "get_storage_backend_type", errcode.Read)}
}

// BulkGetTypeOperation is the bulk get of the `nodes` read of backend types.
func BulkGetTypeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(TypeType(), "bulk_get_storage_backend_types", errcode.Read)}
}

// SearchTypeOperation is the global search of backend types.
func SearchTypeOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(TypeType(), "search_storage_backend_types", errcode.Search)}
}

func operation(t entity.Type, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: t, Permission: rbac.PermissionRead, ActionName: action, CodeOperation: code}
}
