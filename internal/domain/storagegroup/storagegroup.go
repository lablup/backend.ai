package storagegroup

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNameLength is the length limit of a name in characters, the size of the
// `storage_groups.name` column.
const MaxNameLength = 64

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// StorageGroup is a storage group as the layers exchange it.
type StorageGroup struct {
	ID        entity.StorageGroupID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the entity type of a storage group.
func Type() entity.Type { return entity.StorageGroupKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name string
}

// Validate checks the input.
func (in CreateInput) Validate() error { return checkName(errcode.Create, in.Name) }

// UpdateInput is the input of an update. A name left out stays.
type UpdateInput struct {
	Name patch.Value[string]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Name.IsOmitted() }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() {
		return invalid(errcode.Update, "name cannot be null")
	}
	if name, ok := in.Name.Get(); ok {
		return checkName(errcode.Update, name)
	}
	return nil
}

// UpdateItem is one storage group of a partial bulk update.
type UpdateItem struct {
	ID    entity.StorageGroupID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.StorageGroupID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each storage group once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.StorageGroupID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no storage group is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d storage groups are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.StorageGroupID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("storage group %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeBlocked is the conflict of a purge of a storage group that a user, a project or a
// domain still has an assignment of, or that a storage volume is in.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("an assignment of a user, a project or a domain or a storage volume still uses the storage group")
}
