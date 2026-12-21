package artifactrevision

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Observed states of the storage operation of an import and of a cleanup.
const (
	ObservedPulling   = "pulling"
	ObservedVerifying = "verifying"
	ObservedCompleted = "completed"
	ObservedFailed    = "failed"
	ObservedCleaned   = "cleaned"
)

// CleanupSuffix is added to the import id to name the storage operation of a cleanup.
const CleanupSuffix = ":cleanup"

// ImportObjectID is the id of the runtime object of an import.
func ImportObjectID(importID uuid.UUID) string { return importID.String() }

// CleanupObjectID is the id of the runtime object of a cleanup.
func CleanupObjectID(importID uuid.UUID) string { return importID.String() + CleanupSuffix }

// ImportReport is the observation of an import: what the Storage Proxy reports on the
// storage operation. Error is set on a failure.
type ImportReport struct {
	Error              string          `json:"error,omitempty"`
	Digest             *string         `json:"digest,omitempty"`
	SizeBytes          *int64          `json:"size_bytes,omitempty"`
	VerificationResult json.RawMessage `json:"verification_result,omitempty"`
	Progress           *Progress       `json:"progress,omitempty"`
}

// Progress is the sum of the files of an import that are done.
type Progress struct {
	TotalFiles      int64 `json:"total_files"`
	CompletedFiles  int64 `json:"completed_files"`
	TotalBytes      int64 `json:"total_bytes"`
	DownloadedBytes int64 `json:"downloaded_bytes"`
}

// ImportRequest is what the Storage Proxy gets to start an import.
type ImportRequest struct {
	ImportID         uuid.UUID
	RevisionID       uuid.UUID
	ArtifactName     string
	ArtifactType     string
	Version          string
	RemoteRevisionID *uuid.UUID
	RegistryType     string
	RegistryURL      string
	RegistrySettings json.RawMessage
	// RegistryCredential is the credential the import pulls with: the one the import request
	// names, else the one of the registry. nil for a registry with none.
	RegistryCredential *uuid.UUID
	TargetVFolderID    *uuid.UUID
	StorageNamespaceID *uuid.UUID
	StoragePrefix      *string
}

// CleanupRequest is what the Storage Proxy gets to stop an import and remove its files. A
// target vfolder holds the files of a user: KeepFiles is true for it and the Storage Proxy
// only stops the work.
type CleanupRequest struct {
	ImportID           uuid.UUID
	RevisionID         uuid.UUID
	StorageNamespaceID *uuid.UUID
	Key                string
	KeepFiles          bool
}

// Window is the backoff and the size of a read of candidates.
type Window struct {
	Base    time.Duration
	Maximum time.Duration
	Limit   int
}

// Failure is the failure row of an Action that did not commit.
type Failure struct {
	State   State
	Phase   string
	Code    string
	Message string
}

// StartSpec selects the revisions an Action starts the storage operation of: the state, the
// request, the kind of the operation and the phase of the Action, whose failures delay the
// next attempt.
type StartSpec struct {
	State   State
	Desired DesiredState
	Kind    ObjectKind
	Phase   string
}

// ObjectKey names the storage operation of a kind of an import.
type ObjectKey struct {
	ImportID uuid.UUID
	Kind     ObjectKind
}
