package vfolder

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// ObjectKind is the external_kind of the runtime object of a storage operation.
const ObjectKind = "storage_operation"

// Operation is what the Storage Proxy does for a vfolder.
type Operation string

// The operations, named as the Storage Proxy operations (`internal/domain/storageproxy`). The ID
// of an operation is its kind and the vfolder: create_folder:<id>.
const (
	OperationCreateFolder Operation = "create_folder"
	OperationCloneFolder  Operation = "clone_folder"
	OperationPurgeFolder  Operation = "purge_folder"
	// OperationCreateUserDirectory is the creation of the directory of a user in a vfolder. Its ID is
	// create_user_directory:<vfolder id>:<user id>.
	OperationCreateUserDirectory Operation = "create_user_directory"
)

// OperationID returns the ID of the operation on the vfolder, which the Storage Proxy takes as
// the key of the request: a request made twice with one ID is one operation.
func OperationID(op Operation, id entity.VFolderID) string {
	return fmt.Sprintf("%s:%s", op, id)
}

// UserDirectoryOperationID returns the ID of the creation of the directory of the user in the
// vfolder.
func UserDirectoryOperationID(id entity.VFolderID, user entity.UserID) string {
	return fmt.Sprintf("%s:%s:%s", OperationCreateUserDirectory, id, user)
}

// Observed is the state of a storage operation as the Storage Proxy reports it.
type Observed string

// The observed states.
const (
	ObservedRunning   Observed = "running"
	ObservedSucceeded Observed = "succeeded"
	ObservedFailed    Observed = "failed"
)

// Status is one report of an operation. Code and Message describe a failure. A request the
// Storage Proxy refuses for good is reported as failed. RelativePath is the path of the folder,
// relative to the volume root, that a succeeded create or clone made; it is empty for the others.
type Status struct {
	ID           string
	State        Observed
	Code         string
	Message      string
	RelativePath string
}

// Listing is what ListOperations says of one operation: a Status, or Resend when the attempt the
// Storage Proxy holds will not produce one (it failed in a way a new attempt can fix, or its request
// is gone) and the operation is to be requested again, or Err when the answer for the operation
// cannot be used (the Storage Proxy did not answer, or the state it returned does not verify). An
// Err concerns only its operation. With Resend, Status is the failed state that caused it, and is
// zero when there is none (the request is gone or was never answered).
type Listing struct {
	ID     string
	Status Status
	Resend bool
	Err    error
}

// Attempt is the attempt state of the Storage Proxy request of an operation, which the Manager
// worker keeps in the database. It is written before the request is sent, so a restart resumes from
// it. Number is the latest attempt and ExpiresAt the expiry of its request. Dead is set when the
// attempt will not run (it failed in a way the next attempt fixes, or its request expired unrun), and
// the next request is the next attempt. Unconfirmed is set until the Storage Proxy has answered the
// request (202, or 409 for a request it already holds). Failures counts the failed states of the operation
// that the next attempt fixes (it never goes down), and NextAt is the earliest time of the next attempt (zero for none).
type Attempt struct {
	Number      int
	ExpiresAt   time.Time
	Dead        bool
	Unconfirmed bool
	Failures    int
	NextAt      time.Time
}

// OperationQuery names an operation to ask the Storage Proxy about and the volume it runs on.
type OperationQuery struct {
	ID     string
	Volume string
}

// Folder is the folder of a vfolder on a storage volume. RelativePath is the path the Storage
// Proxy reported when it made the folder, relative to the volume root; it is empty before.
type Folder struct {
	VolumeID     entity.StorageVolumeID
	VolumeName   string
	QuotaScopeID string
	VFolderID    entity.VFolderID
	RelativePath string
}

// FolderRequest is a request to make or delete a folder. MaxQuotaScopeSize is the limit of
// the quota scope in bytes, 0 for none. Mode is the permission mode of a new folder.
type FolderRequest struct {
	OperationID       string
	Folder            Folder
	MaxQuotaScopeSize int64
	Mode              uint32
}

// CloneRequest is a request to copy the folder of Source to Folder.
type CloneRequest struct {
	OperationID       string
	Source            Folder
	Folder            Folder
	MaxQuotaScopeSize int64
	Mode              uint32
}

// Work is what the worker needs to request the storage operation of a vfolder: its folder, the
// folder of its source for a clone, and the limit of its quota scope. Clone is true for a vfolder
// made from a source, whether or not the folder of the source is known (Source). Clone follows
// source_vfolder_id, which the database sets to null when the source row is deleted: a vfolder
// whose source is purged before its clone ends is no longer a Clone, and the poll follows its
// create operation, which the vfolder never requested. PathMissing is true when a create or clone
// operation of the vfolder is recorded as succeeded, or as failed with CodePathMissing (the Storage
// Proxy made the folder and reported no path), and the relative path is not recorded: a folder exists
// at a path nobody recorded. A vfolder whose create or clone failed with another code made no folder.
type Work struct {
	ID                entity.VFolderID
	Clone             bool
	PathMissing       bool
	Folder            Folder
	Source            *Folder
	MaxQuotaScopeSize int64
}

// PurgeResult is what the purge did: Purged are the vfolders it deleted, Waiting those a
// kernel or a clone in progress still uses or whose folder is not deleted yet, and WithModelCard
// those a model card names, which the purge does not delete.
type PurgeResult struct {
	Purged        []entity.VFolderID
	Waiting       []entity.VFolderID
	WithModelCard []entity.VFolderID
}

// Failure is the reason a worker request did not work: ErrorCode and Message go to the history.
type Failure struct {
	ID      entity.VFolderID
	Code    string
	Message string
}

// The error codes of the failure rows the worker writes, and of the failed statuses it reports
// without asking the Storage Proxy.
const (
	CodeStorageUnavailable = "storage_unavailable"
	CodeModelCard          = "model_card"
	CodeSourcePathMissing  = "source_path_missing"
	CodeCloneAcrossVolume  = "clone_across_volumes"
	CodePathMissing        = "relative_path_missing"
	// CodeFolderPathMissing: the vfolder of a user directory has no recorded relative path.
	CodeFolderPathMissing = "folder_path_missing"
	// CodeUIDMissing: the kernels that mount a user directory run as root, so it has no owner.
	CodeUIDMissing = "uid_missing"
	// CodeVFolderFailed: the vfolder of a user directory is not available (failed or deleted)
	// and no request was made.
	CodeVFolderFailed = "vfolder_failed"
)

// Backoff is the wait after a failed attempt: it starts at Base, doubles for each attempt and
// stops at Max.
type Backoff struct {
	Base time.Duration
	Max  time.Duration
}
