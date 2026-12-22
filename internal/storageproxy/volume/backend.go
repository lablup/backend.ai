package volume

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// Folder is the input of the creation of a vfolder.
type Folder struct {
	Scope   storageproxy.QuotaScope
	VFolder entity.VFolderID
	// Limit is the size limit of the quota scope in bytes. Zero means no limit.
	Limit int64
	// UID is the uid of the requester.
	UID uint32
}

// Clone is the input of the copy of a vfolder into a new one.
type Clone struct {
	Folder
	// Source is the path of the source vfolder, relative to the volume root.
	Source string
	// Attempt is the number of the attempt. Each attempt copies into a directory of its own.
	Attempt int
}

// Purge is the input of the deletion of a vfolder.
type Purge struct {
	VFolder entity.VFolderID
	// Path is the path of the vfolder, relative to the volume root.
	Path string
}

// UserDirectory is the input of the creation of the directory of a user in a vfolder.
type UserDirectory struct {
	Scope   storageproxy.QuotaScope
	VFolder entity.VFolderID
	// Path is `<vfolder path>.users/<user id>`, relative to the volume root.
	Path string
	// UID is the uid of the user, the owner of the directory.
	UID uint32
}

// UploadSweep is the input of the deletion of the abandoned uploads.
type UploadSweep struct {
	// Retention is how long an upload stays after it last got bytes.
	Retention time.Duration
	// Limit is the most uploads one sweep deletes.
	Limit int
}

// UploadSweepResult counts what a sweep did.
type UploadSweepResult struct {
	Removed int
	// Unknown is the number of entries of the staging directories that are not of an upload. They stay.
	Unknown int
	// Failed is the number of quota scopes and uploads that could not be read or deleted.
	Failed int
	// FirstError is the first of the failures.
	FirstError error
}

// Usage is the usage file of a volume: the bytes of each quota scope, by its id.
type Usage struct {
	Volume    string           `json:"volume"`
	UpdatedAt time.Time        `json:"updated_at"`
	Scopes    map[string]int64 `json:"scopes"`
}

// Backend runs the operations of a volume. Every operation is idempotent: running it again on its
// result succeeds, so the Storage Proxy worker can run a new attempt of an operation whose
// earlier attempt ended midway.
type Backend interface {
	// CreateFolder makes the vfolder and returns its path relative to the volume root.
	CreateFolder(ctx context.Context, in Folder) (string, error)
	// CloneFolder copies the source vfolder into a new vfolder and returns its path.
	CloneFolder(ctx context.Context, in Clone) (string, error)
	// PurgeFolder deletes the vfolder, its user directories and its uploads in progress.
	PurgeFolder(ctx context.Context, in Purge) error
	// CreateUserDirectory makes the directory of a user, or checks and fixes the mode of one
	// that exists. A directory of another owner is a Failure with CodeOwnerMismatch.
	CreateUserDirectory(ctx context.Context, in UserDirectory) error
	// RefreshUsage computes the usage of each quota scope and writes the usage file.
	RefreshUsage(ctx context.Context) error
	// SweepUploads deletes the abandoned uploads of the staging directories. It returns an error
	// only when ctx ends; what it could not sweep is counted in the result.
	SweepUploads(ctx context.Context, in UploadSweep) (UploadSweepResult, error)
	// Close releases the volume.
	Close() error
}
