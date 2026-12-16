package artifactregistry

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The sizes of the columns.
const (
	MaxNameLength = 255
	MaxURLLength  = 512
	MaxTypeLength = 64
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Registry is an artifact registry.
type Registry struct {
	ID   entity.ArtifactRegistryID
	Name string
	// Type is the name of the entity extension of the registry.
	Type     string
	URL      string
	Settings entityext.Settings
	// CredentialID is nil where the registry has no credential.
	CredentialID *entity.CredentialID
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of an artifact registry.
func Type() entity.Type { return entity.ArtifactRegistryKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name         string
	Type         string
	URL          string
	Settings     entityext.Settings
	CredentialID *entity.CredentialID
}

// Validate checks the lengths. The settings and the credential are checked with the entity
// extension of the type (Extension.Check).
func (in CreateInput) Validate() error {
	if err := checkLength(errcode.Create, "name", in.Name, MaxNameLength); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "type", in.Type, MaxTypeLength); err != nil {
		return err
	}
	return checkLength(errcode.Create, "url", in.URL, MaxURLLength)
}

// UpdateInput is the input of an update. A field left out stays. The type does not change.
// A null credential detaches it.
type UpdateInput struct {
	Name         patch.Value[string]
	URL          patch.Value[string]
	Settings     patch.Value[entityext.Settings]
	CredentialID patch.Value[entity.CredentialID]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.URL.IsOmitted() && in.Settings.IsOmitted() && in.CredentialID.IsOmitted()
}

// Validate checks the input. Name, url and settings are not cleared.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() || in.URL.IsNull() || in.Settings.IsNull() {
		return invalid(errcode.Update, "name, url and settings of an artifact registry cannot be null")
	}
	if v, ok := in.Name.Get(); ok {
		if err := checkLength(errcode.Update, "name", v, MaxNameLength); err != nil {
			return err
		}
	}
	if v, ok := in.URL.Get(); ok {
		return checkLength(errcode.Update, "url", v, MaxURLLength)
	}
	return nil
}

// UpdateItem is one registry of a partial bulk update.
type UpdateItem struct {
	ID    entity.ArtifactRegistryID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ArtifactRegistryID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each registry once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ArtifactRegistryID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no artifact registry is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d artifact registries are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ArtifactRegistryID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("artifact registry %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeConflict is the conflict of a purge of a registry that has artifacts.
func PurgeConflict() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg("the artifact registry has artifacts")
}

func checkLength(op errcode.Operation, field, v string, limit int) error {
	if n := utf8.RuneCountInString(v); n < 1 || n > limit {
		return invalid(op, fmt.Sprintf("%s has %d characters, not between 1 and %d", field, n, limit))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
