// Package storagenamespace holds the storage namespace as the layers exchange it and its
// rules: the input checks, the operations the gate decides and the search filter.
package storagenamespace

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxNamespaceLength is the size of the column.
const MaxNamespaceLength = 1024

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Namespace is a storage namespace: a bucket of an object storage or a path below the base
// path of a vfs storage.
type Namespace struct {
	ID                entity.StorageNamespaceID
	ArtifactStorageID entity.ArtifactStorageID
	Namespace         string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Type is the entity type of a storage namespace.
func Type() entity.Type { return entity.StorageNamespaceKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	ArtifactStorageID entity.ArtifactStorageID
	Namespace         string
}

// Validate checks the length. The rule of the storage type checks the value.
func (in CreateInput) Validate() error {
	if n := utf8.RuneCountInString(in.Namespace); n > MaxNamespaceLength {
		return Invalid(errcode.Create, fmt.Sprintf("namespace has %d characters, over the limit %d", n, MaxNamespaceLength))
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each namespace once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.StorageNamespaceID) error {
	switch {
	case len(ids) == 0:
		return Invalid(op, "no storage namespace is named")
	case len(ids) > MaxBulkItems:
		return Invalid(op, fmt.Sprintf("%d storage namespaces are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.StorageNamespaceID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return Invalid(op, fmt.Sprintf("storage namespace %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Invalid is the invalid input error of op.
func Invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// Filter is the filter of a search. The conditions that are set apply together, and And, Or
// and Not nest filters.
type Filter struct {
	EntityID          *query.UUIDFilter
	ArtifactStorageID *query.UUIDFilter
	Namespace         *query.StringFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
	Labels            *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// IsEmpty reports whether the filter sets no condition.
func (f Filter) IsEmpty() bool {
	return f.EntityID == nil && f.ArtifactStorageID == nil && (f.Namespace == nil || f.Namespace.IsEmpty()) &&
		f.CreatedAt == nil && f.UpdatedAt == nil && f.Labels == nil && f.And == nil && f.Or == nil && f.Not == nil
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderNamespace
)

// SearchInput is the input of a search.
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

// ListInput is the input of the list under artifact storages.
type ListInput struct {
	Storages []entity.ArtifactStorageID
	Filter   Filter
	Order    []query.Order[OrderField]
	Page     query.Page
	Skip     query.Skip
}

// StorageList is the page of the namespaces of one artifact storage; it is empty for a
// storage in which the caller may not read namespaces.
type StorageList struct {
	StorageID entity.ArtifactStorageID
	Page      query.Result[Namespace]
}
