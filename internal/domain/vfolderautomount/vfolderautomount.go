package vfolderautomount

import (
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// MountPermission is the permission an auto mount gives, the value of
// `vfolder_auto_mounts.mount_permission`.
type MountPermission string

// The mount permissions of an auto mount.
const (
	MountReadOnly  MountPermission = "ro"
	MountReadWrite MountPermission = "rw"
)

// Valid reports whether p is one of the two values.
func (p MountPermission) Valid() bool { return p == MountReadOnly || p == MountReadWrite }

// Name returns the name the REST and GraphQL enums use, in lower case: read_only or read_write.
func (p MountPermission) Name() string {
	if p == MountReadOnly {
		return "read_only"
	}
	return "read_write"
}

// MountPermissionOf returns the permission a name of the REST or GraphQL enum stands for,
// whatever its case. It reports false for another name.
func MountPermissionOf(name string) (MountPermission, bool) {
	switch strings.ToLower(name) {
	case "read_only":
		return MountReadOnly, true
	case "read_write":
		return MountReadWrite, true
	}
	return "", false
}

// DefaultSubpath is the subpath of an auto mount that gives none.
const DefaultSubpath = "."

// AutoMount is a vfolder auto mount as the layers exchange it. Exactly one of ProjectID and
// UserID is set. State is ready or deleted.
type AutoMount struct {
	ID               entity.VFolderAutoMountID
	ProjectID        *entity.ProjectID
	UserID           *entity.UserID
	VFolderID        entity.VFolderID
	MountDestination string
	Subpath          string
	MountPermission  MountPermission
	State            lifecycle.State
	CreatedAt        time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time
}

// Type is the entity type of an auto mount.
func Type() entity.Type { return entity.VFolderAutoMountKind{}.Type() }
