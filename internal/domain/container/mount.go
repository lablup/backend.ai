package container

import "github.com/lablup/backend.ai/internal/domain/entity"

// Mount is a vfolder mount of a container. VolumeID and VolumePath name where the vfolder is:
// the storage volume and the path relative to its root. VolumeID is nil for a vfolder that is
// on no managed volume, and VolumePath is empty while the Storage Proxy has not reported the
// relative path of the vfolder.
type Mount struct {
	VFolderID   entity.VFolderID
	VolumeID    *entity.StorageVolumeID
	VolumePath  string
	Subpath     string
	Destination string
	Permission  string
	Kind        MountKind
}

// MountKind is what a mount takes of its vfolder.
type MountKind string

const (
	// MountVFolder is the root of the vfolder. An empty kind is the same.
	MountVFolder MountKind = "vfolder"
	// MountUserDirectory is the directory of the owner of the container in the vfolder
	// (storageproxy.UserDirectoryPath of VolumePath and the id of the owner).
	MountUserDirectory MountKind = "user-directory"
)
