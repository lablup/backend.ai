// Package artifact holds the rules of an artifact: a model, a package or an image found in
// an artifact registry. It has a soft delete and no desired state. It imports
// internal/domain only.
package artifact

import (
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Type is the entity type of an artifact.
func Type() entity.Type { return entity.ArtifactKind{}.Type() }

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MaxDescriptionLength is the number of characters of a description at most.
const MaxDescriptionLength = 65535

// The artifact types.
const (
	TypeModel   = "model"
	TypePackage = "package"
	TypeImage   = "image"
)

// Artifact is a model, a package or an image of an artifact registry.
type Artifact struct {
	ID                 entity.ArtifactID
	Type               string
	Name               string
	RegistryID         entity.ArtifactRegistryID
	SourceRegistryType *string
	SourceRegistryID   *uuid.UUID
	Description        *string
	Readonly           bool
	Extra              json.RawMessage
	// State is ready or deleted.
	State     lifecycle.State
	DeletedAt *time.Time
	ScannedAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// UpdateInput is the input of an update. A field left out stays, and a null description
// clears it.
type UpdateInput struct {
	Description patch.Value[string]
	Readonly    patch.Value[bool]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Description.IsOmitted() && in.Readonly.IsOmitted() }

// Validate checks the input. Readonly is not cleared.
func (in UpdateInput) Validate() error {
	if in.Readonly.IsNull() {
		return invalid(errcode.Update, "readonly of an artifact cannot be null")
	}
	if v, ok := in.Description.Get(); ok && utf8.RuneCountInString(v) > MaxDescriptionLength {
		return invalid(errcode.Update, fmt.Sprintf("description has more than %d characters", MaxDescriptionLength))
	}
	return nil
}

// UpdateItem is one artifact of a partial bulk update.
type UpdateItem struct {
	ID    entity.ArtifactID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ArtifactID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each artifact once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ArtifactID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no artifact is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d artifacts are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ArtifactID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("artifact %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeConflict is the conflict of a purge of an artifact that is not soft deleted or has a
// revision that is not scanned.
func PurgeConflict(msg string) error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg(msg)
}

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
