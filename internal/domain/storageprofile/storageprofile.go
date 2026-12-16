package storageprofile

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNameLength is the length limit of a name in characters, the size of the
// `storage_profiles.name` column.
const MaxNameLength = 256

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MountPermission is a mount permission a profile gives a new folder, as the database stores it.
type MountPermission string

// The mount permissions.
const (
	MountNone      MountPermission = "none"
	MountReadOnly  MountPermission = "ro"
	MountReadWrite MountPermission = "rw"
)

// StorageProfile is a storage profile as the layers exchange it. A nil default volume or
// mount permission is not set.
type StorageProfile struct {
	ID                     entity.StorageProfileID
	Name                   string
	DefaultStorageVolumeID *entity.StorageVolumeID
	DefaultMountPermission *MountPermission
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// Type is the entity type of a storage profile.
func Type() entity.Type { return entity.StorageProfileKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name                   string
	DefaultStorageVolumeID *entity.StorageVolumeID
	DefaultMountPermission *MountPermission
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	return checkMount(errcode.Create, in.DefaultMountPermission)
}

// UpdateInput is the input of an update. A field left out stays, and a default volume or
// mount permission set to null is cleared. The name is not cleared.
type UpdateInput struct {
	Name                   patch.Value[string]
	DefaultStorageVolumeID patch.Value[entity.StorageVolumeID]
	DefaultMountPermission patch.Value[MountPermission]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.DefaultStorageVolumeID.IsOmitted() && in.DefaultMountPermission.IsOmitted()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() {
		return invalid(errcode.Update, "name cannot be null")
	}
	if name, ok := in.Name.Get(); ok {
		if err := checkName(errcode.Update, name); err != nil {
			return err
		}
	}
	if m, ok := in.DefaultMountPermission.Get(); ok {
		return checkMount(errcode.Update, &m)
	}
	return nil
}

// UpdateItem is one storage profile of a partial bulk update.
type UpdateItem struct {
	ID    entity.StorageProfileID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.StorageProfileID { return it.ID }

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

func checkMount(op errcode.Operation, m *MountPermission) error {
	if m == nil {
		return nil
	}
	switch *m {
	case MountNone, MountReadOnly, MountReadWrite:
		return nil
	}
	return invalid(op, fmt.Sprintf("%q is not a mount permission", string(*m)))
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each storage profile once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.StorageProfileID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no storage profile is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d storage profiles are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.StorageProfileID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("storage profile %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeBlocked is the conflict of a purge of a storage profile that a user, a project, a
// domain or one of their storage group assignments still names.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a user, a project, a domain or a storage group assignment still uses the storage profile")
}
