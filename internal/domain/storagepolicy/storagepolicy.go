package storagepolicy

import (
	"fmt"
	"math"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNameLength is the length limit of a name in characters, the size of the
// `storage_policies.name` column.
const MaxNameLength = 256

// MaxVfolderCountValue is the largest maxVfolderCount, the size of the `storage_policies.max_vfolder_count` column.
const MaxVfolderCountValue = math.MaxInt32

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Permission is an operation a storage policy allows, as the database stores it.
type Permission string

// The operations a storage policy allows.
const (
	PermissionCreateVFolder             Permission = "create-vfolder"
	PermissionModifyVFolder             Permission = "modify-vfolder"
	PermissionDeleteVFolder             Permission = "delete-vfolder"
	PermissionMountInSession            Permission = "mount-in-session"
	PermissionUploadFile                Permission = "upload-file"
	PermissionDownloadFile              Permission = "download-file"
	PermissionInviteOthers              Permission = "invite-others"
	PermissionSetUserSpecificPermission Permission = "set-user-specific-permission"
)

// Permissions lists the eight operations.
func Permissions() []Permission {
	return []Permission{
		PermissionCreateVFolder, PermissionModifyVFolder, PermissionDeleteVFolder, PermissionMountInSession,
		PermissionUploadFile, PermissionDownloadFile, PermissionInviteOthers, PermissionSetUserSpecificPermission,
	}
}

// StoragePolicy is a storage policy as the layers exchange it. A nil limit is no limit, and an
// empty Permissions allows no operation.
type StoragePolicy struct {
	ID                entity.StoragePolicyID
	Name              string
	MaxVfolderCount   *int
	MaxQuotaScopeSize *int64
	Permissions       []Permission
	// IsUserDefault marks the policy a user made with no policy takes. At most one policy has it.
	IsUserDefault bool
	// IsProjectDefault marks the policy a project made with no policy takes. At most one policy has it.
	IsProjectDefault bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Type is the entity type of a storage policy.
func Type() entity.Type { return entity.StoragePolicyKind{}.Type() }

// CreateInput is the input of a create. A nil limit is no limit and nil Permissions allow
// no operation.
type CreateInput struct {
	Name              string
	MaxVfolderCount   *int
	MaxQuotaScopeSize *int64
	Permissions       []Permission
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > MaxNameLength {
		return invalid(errcode.Create, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	if in.MaxVfolderCount != nil {
		if err := checkCount(errcode.Create, *in.MaxVfolderCount); err != nil {
			return err
		}
	}
	if in.MaxQuotaScopeSize != nil {
		if err := checkLimit(errcode.Create, "maxQuotaScopeSize", *in.MaxQuotaScopeSize); err != nil {
			return err
		}
	}
	return checkPermissions(errcode.Create, in.Permissions)
}

// UpdateInput is the input of an update. A field left out stays, and a limit set to null is
// cleared. The name is not changed. Permissions replaces the list; nil leaves it.
type UpdateInput struct {
	MaxVfolderCount   patch.Value[int]
	MaxQuotaScopeSize patch.Value[int64]
	Permissions       []Permission
	// IsUserDefault true makes the policy the user default and takes the mark from the former
	// default. false and null are invalid input: the default changes by setting another policy.
	IsUserDefault patch.Value[bool]
	// IsProjectDefault is IsUserDefault for the project default.
	IsProjectDefault patch.Value[bool]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.MaxVfolderCount.IsOmitted() && in.MaxQuotaScopeSize.IsOmitted() && in.Permissions == nil && !in.SetsDefault()
}

// SetsDefault reports whether the input sets is_user_default or is_project_default.
func (in UpdateInput) SetsDefault() bool {
	return !in.IsUserDefault.IsOmitted() || !in.IsProjectDefault.IsOmitted()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.IsUserDefault.IsNull() || in.IsProjectDefault.IsNull() {
		return invalid(errcode.Update, "is_user_default and is_project_default cannot be null")
	}
	if v, ok := in.IsUserDefault.Get(); ok && !v {
		return invalid(errcode.Update, "is_user_default cannot be false: the default changes by setting another policy to true")
	}
	if v, ok := in.IsProjectDefault.Get(); ok && !v {
		return invalid(errcode.Update, "is_project_default cannot be false: the default changes by setting another policy to true")
	}
	if v, ok := in.MaxVfolderCount.Get(); ok {
		if err := checkCount(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.MaxQuotaScopeSize.Get(); ok {
		if err := checkLimit(errcode.Update, "maxQuotaScopeSize", v); err != nil {
			return err
		}
	}
	return checkPermissions(errcode.Update, in.Permissions)
}

// UpdateItem is one storage policy of a partial bulk update.
type UpdateItem struct {
	ID    entity.StoragePolicyID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.StoragePolicyID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkLimit(op errcode.Operation, field string, v int64) error {
	if v < 0 {
		return invalid(op, field+" is negative")
	}
	return nil
}

func checkCount(op errcode.Operation, v int) error {
	if v < 0 || v > MaxVfolderCountValue {
		return invalid(op, fmt.Sprintf("maxVfolderCount is outside 0 to %d", MaxVfolderCountValue))
	}
	return nil
}

// checkPermissions rejects a value that is not one of the eight and a value named twice.
func checkPermissions(op errcode.Operation, perms []Permission) error {
	all := Permissions()
	for i, p := range perms {
		if !slices.Contains(all, p) {
			return invalid(op, fmt.Sprintf("%q is not an operation a storage policy allows", string(p)))
		}
		if slices.Contains(perms[:i], p) {
			return invalid(op, fmt.Sprintf("operation %q is named twice", string(p)))
		}
	}
	return nil
}

// ValidateBulkItems checks the items of a partial bulk update: the default marks are set by an
// update of one policy, which has the superadmin gate of the mark, so an item that sets one is
// invalid input.
func ValidateBulkItems(items []UpdateItem) error {
	for _, it := range items {
		if it.Input.SetsDefault() {
			return invalid(errcode.Update, "is_user_default and is_project_default are set by an update of one storage policy, not by a partial bulk update")
		}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each storage policy once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.StoragePolicyID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no storage policy is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d storage policies are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.StoragePolicyID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("storage policy %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeBlocked is the conflict of a purge of a storage policy that a user, a project, a
// domain or one of their storage group assignments still names.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a user, a project, a domain or a storage group assignment still uses the storage policy")
}

// PurgeDefault is the conflict of a purge of the policy that is the user default or the project
// default: the default changes by setting another policy.
func PurgeDefault() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("the storage policy is the user default or the project default: set another policy as the default first")
}
