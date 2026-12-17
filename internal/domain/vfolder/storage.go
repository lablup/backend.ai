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

// The operations. The ID of an operation is its kind and the vfolder: create:<id>.
const (
	OperationCreateFolder Operation = "create"
	OperationCloneFolder  Operation = "clone"
	// OperationPurgeFolder keeps the value "delete" because it is part of stored operation keys.
	OperationPurgeFolder Operation = "delete"
)

// OperationID returns the ID of the operation on the vfolder, which the Storage Proxy takes as
// the key of the request: a request made twice with one ID is one operation.
func OperationID(op Operation, id entity.VFolderID) string {
	return fmt.Sprintf("%s:%s", op, id)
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
// Storage Proxy refuses for good is reported as failed.
type Status struct {
	ID      string
	State   Observed
	Code    string
	Message string
}

// Folder is the folder of a vfolder on a storage volume.
type Folder struct {
	VolumeID     entity.StorageVolumeID
	VolumeName   string
	QuotaScopeID string
	VFolderID    entity.VFolderID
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
// folder of its source for a clone, and the limit of its quota scope.
type Work struct {
	ID                entity.VFolderID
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

// The error codes of the failure rows the worker writes.
const (
	CodeStorageUnavailable = "storage_unavailable"
	CodeModelCard          = "model_card"
)

// Backoff is the wait after a failed attempt: it starts at Base, doubles for each attempt and
// stops at Max.
type Backoff struct {
	Base time.Duration
	Max  time.Duration
}
