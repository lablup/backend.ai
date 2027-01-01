package vfolder

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MountAccess is what decides how one user mounts one vfolder.
type MountAccess struct {
	// Readable is whether the user holds the READ of the vfolder.
	Readable bool
	// PersonalOwner is whether the user owns the personal project of the vfolder.
	PersonalOwner bool
	// Policy is the permission of the mount policy of the user, nil when there is none.
	Policy *MountPermission
	// Default is the default mount permission of the vfolder.
	Default MountPermission
	// StorageAllowed is whether a storage policy of the user lets it mount the vfolder in a
	// session. Level does not read it.
	StorageAllowed bool
}

// Level is the highest permission the user mounts the vfolder with: none without the READ,
// read write for the owner of a personal vfolder, else the mount policy of the user, else the
// default of the vfolder.
func (a MountAccess) Level() MountPermission {
	switch {
	case !a.Readable:
		return MountNone
	case a.PersonalOwner:
		return MountReadWrite
	case a.Policy != nil:
		return *a.Policy
	}
	return a.Default
}

// RequestedMountPermission reads the permission a mount asks in a request or a session profile:
// read only when it asks none, and read write for the former value wd. Any other value is
// returned as it is; CheckMount refuses one that is neither read only nor read write.
func RequestedMountPermission(asked *string) MountPermission {
	switch {
	case asked == nil:
		return MountReadOnly
	case *asked == "wd":
		return MountReadWrite
	}
	return MountPermission(*asked)
}

// CheckMount refuses a mount of the vfolder with the requested permission: one that is neither
// read only nor read write, above the level of the user, on a vfolder the user mounts not at
// all, or where no storage policy lets the user mount. A permission is never lowered to one
// that would pass.
func CheckMount(op errcode.Operation, id entity.VFolderID, requested MountPermission, a MountAccess) error {
	refuse := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.Forbidden).WithMsg(fmt.Sprintf("vfolder %s: %s", id, msg))
	}
	if requested != MountReadOnly && requested != MountReadWrite {
		return refuse(fmt.Sprintf("the permission %q does not allow a mount", string(requested)))
	}
	if level := a.Level(); level == MountNone || level.Rank() < requested.Rank() {
		return refuse(fmt.Sprintf("the mount permission of the user is %s, which does not allow a %s mount", level.Name(), requested.Name()))
	}
	if !a.StorageAllowed {
		return refuse("no storage policy lets the user mount it in a session")
	}
	return nil
}
