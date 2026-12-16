package artifactregistry

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// The remote states of a scanned revision that the scan does not add.
const (
	RemoteFailed   = "failed"
	RemoteRejected = "rejected"
)

// ScanReport is the observation of a scan that the Storage Proxy reports: what the registry
// holds. Error is set on a failed scan.
type ScanReport struct {
	Artifacts []ScannedArtifact `json:"artifacts"`
	Error     string            `json:"error,omitempty"`
}

// ScannedArtifact is an artifact a scan found.
type ScannedArtifact struct {
	Type               string            `json:"type"`
	Name               string            `json:"name"`
	SourceRegistryType *string           `json:"source_registry_type,omitempty"`
	SourceRegistryID   *uuid.UUID        `json:"source_registry_id,omitempty"`
	Description        *string           `json:"description,omitempty"`
	Extra              json.RawMessage   `json:"extra,omitempty"`
	Revisions          []ScannedRevision `json:"revisions"`
}

// ScannedRevision is a revision a scan found.
type ScannedRevision struct {
	Version          string     `json:"version"`
	Readme           *string    `json:"readme,omitempty"`
	SizeBytes        *int64     `json:"size_bytes,omitempty"`
	Digest           *string    `json:"digest,omitempty"`
	RemoteState      *string    `json:"remote_state,omitempty"`
	RemoteRevisionID *uuid.UUID `json:"remote_revision_id,omitempty"`
	SourceCreatedAt  *time.Time `json:"source_created_at,omitempty"`
	SourceUpdatedAt  *time.Time `json:"source_updated_at,omitempty"`
}

// Observed states of the storage operation of a scan.
const (
	ObservedScanSucceeded = "succeeded"
	ObservedScanFailed    = "failed"
)

// ScanObjectID is the id of the runtime object of a scan, the key of its observation.
func ScanObjectID(id uuid.UUID) string { return "artifact-scan/" + id.String() }

// ScanRequest is what the Storage Proxy gets to start a scan.
type ScanRequest struct {
	ScanID       uuid.UUID
	RegistryType string
	URL          string
	Settings     json.RawMessage
	CredentialID *uuid.UUID
	Options      ScanOptions
}

// Window is the backoff and the size of a read of candidates.
type Window struct {
	Base    time.Duration
	Maximum time.Duration
	Limit   int
}

// Failure is the failure row of a phase that did not commit.
type Failure struct {
	Phase   string
	Code    string
	Message string
}
