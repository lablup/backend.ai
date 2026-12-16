// Package storagevolume holds the storage volume as the layers exchange it and its rules:
// the input checks, the operations the gate decides, the search filter and the permissions a
// user holds on the volumes.
package storagevolume

import (
	"fmt"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// UsageField is a usage value of a volume the API exposes.
type UsageField string

// The usage fields.
const (
	UsagePercentage    UsageField = "percentage"
	UsageUsedBytes     UsageField = "used_bytes"
	UsageCapacityBytes UsageField = "capacity_bytes"
)

// UsageFields returns every usage field.
func UsageFields() []UsageField {
	return []UsageField{UsagePercentage, UsageUsedBytes, UsageCapacityBytes}
}

// Volume is a storage volume.
type Volume struct {
	ID entity.StorageVolumeID
	// Name is the name the service declared.
	Name string
	// StorageBackendID is nil for a volume no service declared yet.
	StorageBackendID *entity.StorageBackendID
	// StorageGroupID is nil for a volume with no storage group.
	StorageGroupID *entity.StorageGroupID
	// StatusStaleAfter is how long a status check counts as current.
	StatusStaleAfter time.Duration
	UsageExposure    []UsageField
	State            lifecycle.State
	// DeletedAt is nil for a ready volume.
	DeletedAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the entity type of a storage volume.
func Type() entity.Type { return entity.StorageVolumeKind{}.Type() }

// UpdateInput is the input of an update. A field left out stays; a storage group set to null
// detaches it. The name does not change.
type UpdateInput struct {
	StatusStaleAfterSeconds patch.Value[int]
	UsageExposure           patch.Value[[]UsageField]
	StorageGroupID          patch.Value[entity.StorageGroupID]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.StatusStaleAfterSeconds.IsOmitted() && in.UsageExposure.IsOmitted() && in.StorageGroupID.IsOmitted()
}

// SetsStorageGroup reports whether the input sets or clears the storage group.
func (in UpdateInput) SetsStorageGroup() bool { return !in.StorageGroupID.IsOmitted() }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.StatusStaleAfterSeconds.IsNull() || in.UsageExposure.IsNull() {
		return invalid(errcode.Update, "status_stale_after_seconds and usage_exposure cannot be null")
	}
	if v, ok := in.StatusStaleAfterSeconds.Get(); ok && v < 1 {
		return invalid(errcode.Update, "status_stale_after_seconds must be at least 1")
	}
	if v, ok := in.UsageExposure.Get(); ok {
		seen := make(map[UsageField]struct{})
		for _, f := range v {
			if !slices.Contains(UsageFields(), f) {
				return invalid(errcode.Update, fmt.Sprintf("%q is not a usage field", f))
			}
			if _, dup := seen[f]; dup {
				return invalid(errcode.Update, fmt.Sprintf("usage field %q is named twice", f))
			}
			seen[f] = struct{}{}
		}
	}
	return nil
}

// UpdateItem is one volume of a partial bulk update.
type UpdateItem struct {
	ID    entity.StorageVolumeID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.StorageVolumeID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each volume once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.StorageVolumeID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no storage volume is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d storage volumes are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.StorageVolumeID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("storage volume %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// Permission is an operation a storage policy allows on a volume.
type Permission string

// The permissions, as the storage policy stores them.
const (
	PermissionCreate         Permission = "create-vfolder"
	PermissionModify         Permission = "modify-vfolder"
	PermissionDelete         Permission = "delete-vfolder"
	PermissionMountInSession Permission = "mount-in-session"
	PermissionUploadFile     Permission = "upload-file"
	PermissionDownloadFile   Permission = "download-file"
	PermissionInviteOthers   Permission = "invite-others"
	PermissionSetUserPerm    Permission = "set-user-specific-permission"
)

// Name returns the name of the permission in the API: `create`, `modify`, `delete`,
// `mount_in_session`, `upload_file`, `download_file`, `invite_others` and `set_user_perm`.
func (p Permission) Name() string {
	switch p {
	case PermissionCreate:
		return "create"
	case PermissionModify:
		return "modify"
	case PermissionDelete:
		return "delete"
	case PermissionMountInSession:
		return "mount_in_session"
	case PermissionUploadFile:
		return "upload_file"
	case PermissionDownloadFile:
		return "download_file"
	case PermissionInviteOthers:
		return "invite_others"
	case PermissionSetUserPerm:
		return "set_user_perm"
	}
	return string(p)
}

// MyPermission is a ready volume and the permissions the policies of the acting user allow on
// it: the union of the policies of the user, the projects of the user and the domain.
type MyPermission struct {
	VolumeID    entity.StorageVolumeID
	Name        string
	Permissions []Permission
}
