package vfolderautomount

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// mountBase is the directory a relative mount destination is resolved under.
const mountBase = "/home/work"

// CreateInput is the input of a create. Exactly one of ProjectID and UserID is set.
type CreateInput struct {
	ProjectID        *entity.ProjectID
	UserID           *entity.UserID
	VFolderID        entity.VFolderID
	MountDestination string
	// Subpath is DefaultSubpath when left out.
	Subpath         *string
	MountPermission MountPermission
}

// Scope returns the project or the user the auto mount is for.
func (in CreateInput) Scope() (entity.RuntimeID, error) {
	switch {
	case in.ProjectID != nil && in.UserID == nil:
		return in.ProjectID.Runtime(), nil
	case in.UserID != nil && in.ProjectID == nil:
		return in.UserID.Runtime(), nil
	}
	return entity.RuntimeID{}, errcode.NewEntity(Type(), errcode.Create, errcode.InvalidInput).
		WithMsg("give projectId or userId, not both")
}

// SubpathValue returns the subpath to store.
func (in CreateInput) SubpathValue() string {
	if in.Subpath == nil {
		return DefaultSubpath
	}
	return *in.Subpath
}

// Validate checks the input: the scope, the permission, the destination and the subpath.
func (in CreateInput) Validate() error {
	if _, err := in.Scope(); err != nil {
		return err
	}
	if !in.MountPermission.Valid() {
		return invalid(errcode.Create, "mountPermission is READ_ONLY or READ_WRITE")
	}
	if err := CheckDestination(errcode.Create, in.MountDestination); err != nil {
		return err
	}
	return CheckSubpath(errcode.Create, in.SubpathValue())
}

// UpdateInput is the input of an update. A field left out stays. At least one is sent.
type UpdateInput struct {
	MountDestination patch.Value[string]
	Subpath          patch.Value[string]
	MountPermission  patch.Value[MountPermission]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.MountDestination.IsOmitted() && in.Subpath.IsOmitted() && in.MountPermission.IsOmitted()
}

// Validate checks the input. Null clears no field: each of the three has a value.
func (in UpdateInput) Validate() error {
	if in.MountDestination.IsNull() || in.Subpath.IsNull() || in.MountPermission.IsNull() {
		return invalid(errcode.Update, "mountDestination, subpath and mountPermission cannot be null")
	}
	if in.IsEmpty() {
		return invalid(errcode.Update, "send at least one of mountDestination, subpath and mountPermission")
	}
	if v, ok := in.MountDestination.Get(); ok {
		if err := CheckDestination(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.Subpath.Get(); ok {
		if err := CheckSubpath(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.MountPermission.Get(); ok && !v.Valid() {
		return invalid(errcode.Update, "mountPermission is READ_ONLY or READ_WRITE")
	}
	return nil
}

// UpdateItem is one auto mount of a partial bulk update.
type UpdateItem struct {
	ID    entity.VFolderAutoMountID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.VFolderAutoMountID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ErrPurgeNotDeleted is the conflict of a purge of an auto mount that is not soft deleted.
func ErrPurgeNotDeleted() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("purge needs a soft deleted auto mount")
}

// ErrRestoreBlocked is the conflict of a restore the statement refused: the auto mount is not
// deleted or its vfolder is not ready.
func ErrRestoreBlocked() error {
	return errcode.NewEntity(Type(), errcode.Restore, errcode.Conflict).
		WithMsg("restore needs a soft deleted auto mount whose vfolder is ready")
}

// CheckUpdatable returns a conflict for an auto mount that is deleted.
func CheckUpdatable(state lifecycle.State) error {
	if state != lifecycle.StateReady {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("a deleted auto mount is not updated")
	}
	return nil
}

// ErrOutsideScope is the conflict of a vfolder that does not belong to the project, or to the
// personal project of the user.
func ErrOutsideScope(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).
		WithMsg("the vfolder is not a vfolder of the project, or of the personal project of the user")
}

// ErrVFolderNotReady is the conflict of a vfolder whose state is not ready.
func ErrVFolderNotReady(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the vfolder is not ready")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each auto mount once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.VFolderAutoMountID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no auto mount is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d auto mounts are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.VFolderAutoMountID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("auto mount %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// reservedNames are the names of the paths a session container has of its own.
func reservedNames() []string {
	return []string{
		".terminfo", ".jupyter", ".tmux.conf", ".ssh",
		"/home/work", "/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/media", "/mnt", "/opt",
		"/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/var", "/home",
	}
}

// reservedName reports whether name is a reserved folder name or matches a reserved pattern.
func reservedName(name string) bool {
	if slices.Contains(reservedNames(), name) {
		return true
	}
	for _, expr := range []string{`^\.[a-z0-9]+rc$`, `^\.[a-z0-9]+_profile$`} {
		if regexp.MustCompile(expr).MatchString(name) {
			return true
		}
	}
	return false
}

// CheckDestination rejects a mount destination that, resolved under /home/work and
// normalized, is a reserved path, a path under one, or a path above one.
func CheckDestination(op errcode.Operation, destination string) error {
	if destination == "" {
		return invalid(op, "mountDestination is empty")
	}
	joined := path.Clean(destination)
	if !path.IsAbs(destination) {
		joined = path.Join(mountBase, destination)
	}
	if joined != mountBase && strings.HasPrefix(joined, mountBase+"/") {
		first, _, _ := strings.Cut(strings.TrimPrefix(joined, mountBase+"/"), "/")
		if reservedName(first) {
			return invalid(op, "the mount destination is a reserved path")
		}
		return nil
	}
	for _, r := range reservedNames() {
		if strings.HasPrefix(r, "/") && (under(joined, r) || under(r, joined)) {
			return invalid(op, "the mount destination is a reserved path")
		}
	}
	return nil
}

// under reports whether p is dir or a path under dir.
func under(p, dir string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, dir+"/")
}

// CheckSubpath rejects a subpath that, normalized, is absolute or leaves the vfolder.
func CheckSubpath(op errcode.Operation, subpath string) error {
	if subpath == "" {
		return invalid(op, "subpath is empty")
	}
	n := path.Clean(subpath)
	if n == ".." || strings.HasPrefix(n, "../") || path.IsAbs(n) {
		return invalid(op, "the subpath is absolute or outside the vfolder")
	}
	return nil
}
