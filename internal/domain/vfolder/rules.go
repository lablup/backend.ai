package vfolder

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MaxNameLength is the length of a vfolder name in characters, at most.
const MaxNameLength = 128

// DefaultFolderMode is the mode the Storage Proxy gives a new folder.
const DefaultFolderMode = 0o775

// CreateInput is the input of a create.
type CreateInput struct {
	Name string
	// ProjectID is the personal project of the acting user when nil.
	ProjectID *entity.ProjectID
	// StorageVolumeID is the default volume of the storage profile when nil.
	StorageVolumeID *entity.StorageVolumeID
	// UsageMode is general when nil.
	UsageMode *UsageMode
	// DefaultMountPermission is the value of the storage profile, or the rule of the owner,
	// when nil.
	DefaultMountPermission *MountPermission
	// Cloneable is false when nil.
	Cloneable *bool
}

// Usage returns the usage mode to store.
func (in CreateInput) Usage() UsageMode {
	if in.UsageMode == nil {
		return UsageGeneral
	}
	return *in.UsageMode
}

// Validate checks the input: the name and the enums.
func (in CreateInput) Validate() error {
	if err := CheckName(errcode.Create, in.Name); err != nil {
		return err
	}
	if in.UsageMode != nil && !in.UsageMode.Valid() {
		return invalid(errcode.Create, "usageMode is GENERAL, MODEL or DATA")
	}
	if in.DefaultMountPermission != nil && !in.DefaultMountPermission.Valid() {
		return invalid(errcode.Create, "defaultMountPermission is NONE, READ_ONLY or READ_WRITE")
	}
	return nil
}

// CloneInput is the input of a clone into a personal vfolder of the caller.
type CloneInput struct {
	SourceID entity.VFolderID
	Name     string
}

// Validate checks the name.
func (in CloneInput) Validate() error { return CheckName(errcode.Create, in.Name) }

// UpdateInput is the input of an update. A field left out stays. At least one is sent.
type UpdateInput struct {
	Name                   patch.Value[string]
	Cloneable              patch.Value[bool]
	DefaultMountPermission patch.Value[MountPermission]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Cloneable.IsOmitted() && in.DefaultMountPermission.IsOmitted()
}

// Validate checks the input. Null clears no field: each of the three has a value.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() || in.Cloneable.IsNull() || in.DefaultMountPermission.IsNull() {
		return invalid(errcode.Update, "name, cloneable and defaultMountPermission cannot be null")
	}
	if in.IsEmpty() {
		return invalid(errcode.Update, "send at least one of name, cloneable and defaultMountPermission")
	}
	if v, ok := in.Name.Get(); ok {
		if err := CheckName(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.DefaultMountPermission.Get(); ok && !v.Valid() {
		return invalid(errcode.Update, "defaultMountPermission is NONE, READ_ONLY or READ_WRITE")
	}
	return nil
}

// UpdateItem is one vfolder of a partial bulk update.
type UpdateItem struct {
	ID    entity.VFolderID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.VFolderID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// PurgeOptions are the options of a purge request.
type PurgeOptions struct {
	// CascadeModelCard deletes the model cards that name the vfolder in the same transaction.
	CascadeModelCard bool
	// Force skips the check of the deployments and the wait for the mounts, and deletes the
	// model cards too.
	Force bool
}

// MountPolicyInput is the write of the mount policy of one user.
type MountPolicyInput struct {
	VFolderID  entity.VFolderID
	UserID     entity.UserID
	Permission MountPermission
}

// Validate checks the permission.
func (in MountPolicyInput) Validate() error {
	if !in.Permission.Valid() {
		return invalid(errcode.Update, "permission is NONE, READ_ONLY or READ_WRITE")
	}
	return nil
}

// MountPolicyPageInput is the input of the list of the mount policies of a vfolder.
type MountPolicyPageInput struct {
	VFolderIDs []entity.VFolderID
	Limit      *int
	Offset     *int
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// reservedNames are the names of the files and directories a session container has of its
// own.
func reservedNames() []string {
	return []string{
		".terminfo", ".jupyter", ".tmux.conf", ".ssh", "/home/work", "/bin", "/boot", "/dev",
		"/etc", "/lib", "/lib64", "/media", "/mnt", "/opt", "/proc", "/root", "/run", "/sbin",
		"/srv", "/sys", "/tmp", "/usr", "/var", "/home",
	}
}

// reservedPatterns are the patterns of the names a session container reserves.
func reservedPatterns() []string {
	return []string{`^\.[a-z0-9]+rc$`, `^\.[a-z0-9]+_profile$`}
}

func reservedName(name string) bool {
	if slices.Contains(reservedNames(), name) {
		return true
	}
	for _, p := range reservedPatterns() {
		if regexp.MustCompile(p).MatchString(name) {
			return true
		}
	}
	return false
}

// CheckName checks the length and the reserved names of a vfolder name.
func CheckName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, "the name has from 1 to 128 characters")
	}
	if reservedName(name) {
		return invalid(op, "the name is reserved")
	}
	return nil
}

// CheckUpdatable returns a conflict for a vfolder that is not ready or failed.
func CheckUpdatable(state lifecycle.State) error {
	if state != lifecycle.StateReady && state != StateFailed {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("only a ready or failed vfolder is updated")
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each vfolder once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.VFolderID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no vfolder is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d vfolders are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.VFolderID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("vfolder %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// DefaultPermission returns the default mount permission of a new vfolder: the value of the
// input, else the model store rule, else the storage profile, else NONE for a personal vfolder
// and READ_WRITE for a project vfolder.
func DefaultPermission(given, profile *MountPermission, personal, modelStore bool) MountPermission {
	switch {
	case modelStore:
		return MountReadOnly
	case given != nil:
		return *given
	case profile != nil:
		return *profile
	case personal:
		return MountNone
	}
	return MountReadWrite
}

// ErrVolumeNotGiven is the bad request of a create with no volume and no default volume.
func ErrVolumeNotGiven() error {
	return invalid(errcode.Create, "no storage volume is given, and no storage profile or setting names a default")
}

// ErrVolumeDeleted is the conflict of a create on a volume that is deleted.
func ErrVolumeDeleted() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the storage volume is deleted")
}

// ErrVolumeForbidden is the refusal of a create on a volume the user may not create in.
func ErrVolumeForbidden() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Forbidden).WithMsg("no storage policy lets the user create a vfolder on the volume")
}

// ErrFileVolumeForbidden is the refusal of a file token for an operation no storage policy lets
// the user do on the volume.
func ErrFileVolumeForbidden() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Forbidden).WithMsg("no storage policy lets the user do the file operation on the volume")
}

// ErrCountLimit is the conflict of a create that reaches a limit of the number of vfolders.
func ErrCountLimit(msg string) error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg(msg)
}

// ErrModelStoreUsage is the bad request of a vfolder of the model store project that is not
// a model vfolder.
func ErrModelStoreUsage(op errcode.Operation) error {
	return invalid(op, "a vfolder of the model store project has usageMode MODEL and defaultMountPermission READ_ONLY")
}

// ErrCloneSource is the conflict of a clone of a vfolder that is not ready, not cloneable or
// unmanaged.
func ErrCloneSource() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).
		WithMsg("only a ready, cloneable vfolder on a storage volume is cloned")
}

// ErrMounted is the conflict of a soft delete of a vfolder a session mounts.
func ErrMounted() error {
	return errcode.NewEntity(Type(), errcode.SoftDelete, errcode.Conflict).WithMsg("a session that is not finished mounts the vfolder")
}

// ErrMountedByDeployment is the conflict of a soft delete of a vfolder a replica without a
// session mounts. The message names the deployments.
func ErrMountedByDeployment(deployments []entity.DeploymentID) error {
	ids := make([]string, len(deployments))
	for i, d := range deployments {
		ids[i] = d.UUID().String()
	}
	msg := "a deployment with a replica that has not ended mounts the vfolder: " + strings.Join(ids, ", ")
	return errcode.NewEntity(Type(), errcode.SoftDelete, errcode.Conflict).WithMsg(msg)
}

// ErrCloneSourceOf is the conflict of a soft delete of the source of a clone in progress.
func ErrCloneSourceOf() error {
	return errcode.NewEntity(Type(), errcode.SoftDelete, errcode.Conflict).WithMsg("a clone of the vfolder is in progress")
}

// ErrNotDeleted is the conflict of a purge of a vfolder that is not soft deleted.
func ErrNotDeleted() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("purge needs a soft deleted vfolder")
}

// ErrDeployed is the conflict of a purge of a vfolder an active deployment uses.
func ErrDeployed() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("an active deployment uses the vfolder; use force to purge it")
}

// ErrModelCard is the conflict of a purge of a vfolder a model card names.
func ErrModelCard() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("a model card names the vfolder; use cascadeModelCard or force")
}

// ErrRestoreBlocked is the conflict of a restore of a vfolder that is not soft deleted, whose
// purge is requested, or whose project is not ready.
func ErrRestoreBlocked() error {
	return errcode.NewEntity(Type(), errcode.Restore, errcode.Conflict).
		WithMsg("restore needs a soft deleted vfolder of a ready project with no purge request")
}

// ErrMountPolicyOwner is the bad request of a mount policy on the owner of a personal vfolder.
func ErrMountPolicyOwner() error {
	return invalid(errcode.Update, "the owner of a personal vfolder has no mount policy")
}

// ErrMountPolicyRaise is the refusal of a mount permission above the one the user holds.
func ErrMountPolicyRaise() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Forbidden).
		WithMsg("only a superadmin, the owner of a personal vfolder and a project governor give a permission above one's own")
}

// ErrMountPolicyMissing is the not found of a purge of a mount policy that does not exist.
func ErrMountPolicyMissing() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.NotFound).WithMsg("the user has no mount policy on the vfolder")
}

// ErrMountPolicySelf is the refusal of a mount policy a user sets on oneself.
func ErrMountPolicySelf() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Forbidden).WithMsg("only a superadmin sets the mount policy of oneself")
}
