// Package artifactrevision holds the rules of an artifact revision: a version of an
// artifact, a field of the artifact. An import and a cleanup are requests in desired_state
// that the worker follows. It imports internal/domain only.
package artifactrevision

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Type is the entity type of an artifact revision, a field type.
func Type() entity.Type { return entity.ArtifactRevisionKind{}.FieldType() }

// OwnerType is the entity type that owns a revision, the artifact.
func OwnerType() entity.Type { return entity.ArtifactKind{}.Type() }

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// State is the state of a revision.
type State string

// The states of a revision.
const (
	StateScanned       State = "scanned"
	StatePulling       State = "pulling"
	StateVerifying     State = "verifying"
	StateNeedsApproval State = "needs_approval"
	StateAvailable     State = "available"
	StateFailed        State = "failed"
	StateRejected      State = "rejected"
	StateCleaning      State = "cleaning"
)

// DesiredState is the request the worker handles. NoRequest is the NULL of the column.
type DesiredState string

// The desired states of a revision.
const (
	NoRequest        DesiredState = ""
	DesiredAvailable DesiredState = "available"
	DesiredScanned   DesiredState = "scanned"
)

// RemoteState is the state of a revision in the remote Backend.AI.
type RemoteState string

// The remote states.
const (
	RemoteScanned   RemoteState = "scanned"
	RemoteAvailable RemoteState = "available"
	RemoteFailed    RemoteState = "failed"
)

// Target is the runtime id of a revision, the target of its history rows.
func Target(id entity.ArtifactRevisionID) entity.RuntimeID {
	return entity.RuntimeID{Type: id.FieldType(), UUID: id.UUID()}
}

// Revision is a version of an artifact.
type Revision struct {
	ID                 entity.ArtifactRevisionID
	ArtifactID         entity.ArtifactID
	Version            string
	Readme             *string
	SizeBytes          *int64
	Digest             *string
	DesiredState       DesiredState
	State              State
	RemoteState        *RemoteState
	RemoteRevisionID   *uuid.UUID
	ImportID           *uuid.UUID
	TargetVFolderID    *entity.VFolderID
	StoragePrefix      *string
	StorageNamespaceID *entity.StorageNamespaceID
	// VerificationResult is the JSON object `{"verifiers": {<name>: {...}}}`, nil before the
	// verification.
	VerificationResult json.RawMessage
	SourceCreatedAt    *time.Time
	SourceUpdatedAt    *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ImportInput is the input of an import request.
type ImportInput struct {
	// TargetVFolderID is the vfolder to import into; nil imports into the storage namespace
	// of the default artifact storage.
	TargetVFolderID *entity.VFolderID
	StoragePrefix   *string
	// CredentialID is the credential the import pulls with; nil uses the credential of the
	// artifact registry.
	CredentialID *entity.CredentialID
	Force        bool
}

// MaxStoragePrefixLength is the number of characters of a storage prefix at most.
const MaxStoragePrefixLength = 1024

// Validate checks the storage prefix.
func (in ImportInput) Validate() error {
	if in.StoragePrefix != nil && (*in.StoragePrefix == "" || len(*in.StoragePrefix) > MaxStoragePrefixLength) {
		return invalid(errcode.Update, fmt.Sprintf("storage prefix has 1 to %d characters", MaxStoragePrefixLength))
	}
	return nil
}

// ImportItem is one revision of a partial bulk import.
type ImportItem struct {
	ID    entity.ArtifactRevisionID
	Input ImportInput
}

// Action is a request on a revision that changes its desired state.
type Action string

// The actions.
const (
	ActionImport  Action = "import"
	ActionCancel  Action = "cancel"
	ActionCleanup Action = "cleanup"
	ActionApprove Action = "approve"
	ActionReject  Action = "reject"
)

// ImportDecision is what Decide answers for an import: refuse it, return the revision as
// it is, or write it.
type ImportDecision int

// The decisions.
const (
	ImportWrite ImportDecision = iota
	// ImportKeep returns the revision unchanged: it is available and force is false.
	ImportKeep
)

// CheckImport applies the rules of an import request to a revision. artifactReady is false
// for a soft deleted artifact. A revision that cannot be imported is a conflict.
func CheckImport(cur Revision, artifactReady, force bool) (ImportDecision, error) {
	switch {
	case !artifactReady:
		return ImportWrite, conflict(errcode.Update, "the artifact is soft deleted")
	case cur.State == StatePulling || cur.State == StateVerifying || cur.State == StateCleaning:
		return ImportWrite, conflict(errcode.Update, "the revision is "+string(cur.State))
	case cur.DesiredState != NoRequest:
		return ImportWrite, conflict(errcode.Update, "the revision has a request that is not handled yet")
	case cur.State == StateNeedsApproval:
		return ImportWrite, conflict(errcode.Update, "the revision needs an approval: approve, reject or clean it up first")
	case cur.State == StateAvailable && !force:
		return ImportKeep, nil
	}
	return ImportWrite, nil
}

// CheckImportAfterScan is the rule of the import a scan of a model requests for the revision it
// found. A revision that is available, pulling, verifying, cleaning, waiting for an approval or
// with a request is ImportKeep: it is left as it is and the scan still succeeds. Any other
// error of CheckImport, such as a soft deleted artifact, is returned and fails the scan.
func CheckImportAfterScan(cur Revision, artifactReady bool) (ImportDecision, error) {
	decision, err := CheckImport(cur, artifactReady, false)
	if err == nil {
		return decision, nil
	}
	if !artifactReady {
		return ImportWrite, err
	}
	switch {
	case cur.State == StatePulling, cur.State == StateVerifying, cur.State == StateCleaning, cur.State == StateNeedsApproval,
		cur.DesiredState != NoRequest:
		return ImportKeep, nil
	}
	return ImportWrite, err
}

// ImportPlace is where the files of an import go: the vfolder, else the storage namespace.
type ImportPlace struct {
	VFolderID          *entity.VFolderID
	StorageNamespaceID *entity.StorageNamespaceID
}

// PlaceImport decides where an import goes. A vfolder that was asked for and is gone
// (requested with no id) is a conflict, so the files never go to the shared storage instead.
// With no vfolder asked for, the files go to defaultNamespace, the first namespace of the
// default artifact storage, and nil is invalid input.
func PlaceImport(requested bool, vfolder *entity.VFolderID, defaultNamespace *entity.StorageNamespaceID) (ImportPlace, error) {
	switch {
	case vfolder != nil:
		return ImportPlace{VFolderID: vfolder}, nil
	case requested:
		return ImportPlace{}, conflict(errcode.Update, "the target vfolder no longer exists")
	case defaultNamespace == nil:
		return ImportPlace{}, NoStorageError()
	}
	return ImportPlace{StorageNamespaceID: defaultNamespace}, nil
}

// CheckCancel is the rule of a cancel: the revision is scanned, pulling or verifying and the
// import is requested.
func CheckCancel(cur Revision) error {
	switch cur.State {
	case StateScanned, StatePulling, StateVerifying:
		if cur.DesiredState == DesiredAvailable {
			return nil
		}
	case StateNeedsApproval, StateAvailable, StateFailed, StateRejected, StateCleaning:
	}
	return conflict(errcode.Update, "no import of the revision is requested or it cannot be canceled")
}

// CheckCleanup is the rule of a cleanup: the revision is needs_approval, available, failed
// or rejected and has no request.
func CheckCleanup(cur Revision) error {
	switch cur.State {
	case StateNeedsApproval, StateAvailable, StateFailed, StateRejected:
		if cur.DesiredState == NoRequest {
			return nil
		}
		return conflict(errcode.Update, "the revision has a request that is not handled yet")
	case StateScanned, StatePulling, StateVerifying, StateCleaning:
	}
	return conflict(errcode.Update, "the revision in "+string(cur.State)+" has no files to clean up")
}

// CheckApproval is the rule of an approve and a reject: the revision needs an approval and has
// no request.
func CheckApproval(cur Revision) error {
	if cur.State != StateNeedsApproval || cur.DesiredState != NoRequest {
		return conflict(errcode.Update, "the revision does not need an approval")
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ArtifactRevisionID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no artifact revision is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d artifact revisions are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ArtifactRevisionID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("artifact revision %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// NoStorageError is the error of an import with no vfolder when no artifact storage is the default.
func NoStorageError() error {
	return invalid(errcode.Update, "no default artifact storage with a namespace: give a target vfolder or mark a storage as the default")
}

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewField(OwnerType(), "revision", op, errcode.InvalidInput).WithMsg(msg)
}

func conflict(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewField(OwnerType(), "revision", op, errcode.Conflict).WithMsg(msg)
}
