package vfolder

import (
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Type is the entity type of a vfolder.
func Type() entity.Type { return entity.VFolderKind{}.Type() }

// The states a vfolder has on top of the deletion lifecycle: the worker makes or copies it
// (creating), or the creation failed (failed).
const (
	StateCreating lifecycle.State = "creating"
	StateFailed   lifecycle.State = "failed"
)

// UsageMode is what a vfolder is for, the value of `vfolders.usage_mode`.
type UsageMode string

// The usage modes.
const (
	UsageGeneral UsageMode = "general"
	UsageModel   UsageMode = "model"
	UsageData    UsageMode = "data"
)

// Valid reports whether m is one of the three values.
func (m UsageMode) Valid() bool { return m == UsageGeneral || m == UsageModel || m == UsageData }

// MountPermission is how a vfolder is mounted, the value of
// `vfolders.default_mount_permission` and of `vfolder_user_mount_policies.permission`.
type MountPermission string

// The mount permissions.
const (
	MountNone      MountPermission = "none"
	MountReadOnly  MountPermission = "ro"
	MountReadWrite MountPermission = "rw"
)

// Valid reports whether p is one of the three values.
func (p MountPermission) Valid() bool {
	return p == MountNone || p == MountReadOnly || p == MountReadWrite
}

// Rank orders the permissions: none is below read only, which is below read write.
func (p MountPermission) Rank() int {
	switch p {
	case MountReadWrite:
		return 2
	case MountReadOnly:
		return 1
	case MountNone:
		return 0
	}
	return 0
}

// Name returns the name the REST and GraphQL enums use, in lower case: none, read_only or
// read_write.
func (p MountPermission) Name() string {
	switch p {
	case MountReadOnly:
		return "read_only"
	case MountReadWrite:
		return "read_write"
	case MountNone:
		return "none"
	}
	return "none"
}

// MountPermissionOf returns the permission a name of the REST or GraphQL enum stands for,
// whatever its case. It reports false for another name.
func MountPermissionOf(name string) (MountPermission, bool) {
	switch strings.ToLower(name) {
	case "none":
		return MountNone, true
	case "read_only":
		return MountReadOnly, true
	case "read_write":
		return MountReadWrite, true
	}
	return "", false
}

// VFolder is a vfolder as the layers exchange it. Permissions and MountPermission are what
// the acting user holds: the store fills them when it reads the vfolder.
type VFolder struct {
	ID                     entity.VFolderID
	Name                   string
	UsageMode              UsageMode
	Cloneable              bool
	DefaultMountPermission MountPermission
	ProjectID              entity.ProjectID
	CreatorID              *entity.UserID
	StorageVolumeID        *entity.StorageVolumeID
	UnmanagedPath          *string
	QuotaScopeID           string
	SourceVFolderID        *entity.VFolderID
	State                  lifecycle.State
	DesiredState           lifecycle.DesiredState
	ForceRequestedAt       *time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
	DeletedAt              *time.Time

	Permissions     rbac.Permission
	MountPermission MountPermission

	// OwnerUserEmail is the email of the user who owns the personal project. It is nil for a
	// vfolder of another project and for an owner that is purged. OwnerProjectName is the name of
	// the project, nil for a personal project. The store fills both when it reads the vfolder,
	// whatever the permission on the user or the project.
	OwnerUserEmail   *string
	OwnerProjectName *string
}

// MountPolicy is the mount permission of one user on a vfolder. It is a field of the vfolder,
// identified by the vfolder and the user.
type MountPolicy struct {
	VFolderID  entity.VFolderID
	UserID     entity.UserID
	Permission MountPermission
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// QuotaScopeID returns the quota scope of the vfolders of a project: `user:<id>` of the owner
// of a personal project, `project:<id>` of another.
func QuotaScopeID(personalOwner *entity.UserID, project entity.ProjectID) string {
	if personalOwner != nil {
		return "user:" + personalOwner.UUID().String()
	}
	return "project:" + project.UUID().String()
}
