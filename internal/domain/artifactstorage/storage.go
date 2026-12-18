// Package artifactstorage holds the artifact storage as the layers exchange it and its rules:
// the input checks, the entity extensions (`object_storage`, `vfs_storage`), the operations the
// gate decides and the search filter.
package artifactstorage

import (
	"encoding/json"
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
	MaxNameLength      = 256
	MaxTypeLength      = 64
	MaxProxyNameLength = 256
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Storage is an artifact storage. Settings holds the public values of the entity extension
// named by Type, and no secret.
type Storage struct {
	ID               entity.ArtifactStorageID
	Name             string
	Type             string
	Settings         entityext.Settings
	StorageProxyName string
	// CredentialID is nil for a storage with no credential.
	CredentialID *entity.CredentialID
	// IsDefault marks the storage an import with no vfolder goes to. At most one storage has it.
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the entity type of an artifact storage.
func Type() entity.Type { return entity.ArtifactStorageKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Name             string
	Type             string
	Settings         json.RawMessage
	StorageProxyName string
	CredentialID     *entity.CredentialID
	// IsDefault makes the storage the default one; the mark of the former default goes.
	IsDefault bool
}

// Validate checks the lengths of the input. The entity extension checks the settings.
func (in CreateInput) Validate() error {
	if err := checkLength(errcode.Create, "name", in.Name, MaxNameLength); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "type", in.Type, MaxTypeLength); err != nil {
		return err
	}
	return checkLength(errcode.Create, "storage_proxy_name", in.StorageProxyName, MaxProxyNameLength)
}

// UpdateInput is the input of an update. A field left out stays; a credential set to null is
// detached. The type does not change.
type UpdateInput struct {
	Name             patch.Value[string]
	Settings         patch.Value[json.RawMessage]
	StorageProxyName patch.Value[string]
	CredentialID     patch.Value[entity.CredentialID]
	// IsDefault true makes the storage the default one and takes the mark from the former
	// default; false removes the mark.
	IsDefault patch.Value[bool]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Settings.IsOmitted() && in.StorageProxyName.IsOmitted() && in.CredentialID.IsOmitted() && in.IsDefault.IsOmitted()
}

// Validate checks the input. The name, the settings, the proxy name and is_default cannot be null.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() || in.Settings.IsNull() || in.StorageProxyName.IsNull() || in.IsDefault.IsNull() {
		return invalid(errcode.Update, "name, settings, storage_proxy_name and is_default of an artifact storage cannot be null")
	}
	if v, ok := in.Name.Get(); ok {
		if err := checkLength(errcode.Update, "name", v, MaxNameLength); err != nil {
			return err
		}
	}
	if v, ok := in.StorageProxyName.Get(); ok {
		return checkLength(errcode.Update, "storage_proxy_name", v, MaxProxyNameLength)
	}
	return nil
}

// UpdateItem is one storage of a partial bulk update.
type UpdateItem struct {
	ID    entity.ArtifactStorageID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ArtifactStorageID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each storage once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ArtifactStorageID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no artifact storage is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d artifact storages are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ArtifactStorageID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("artifact storage %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ValidateUpdateItems checks the items of a partial bulk update: at most one item makes its
// storage the default.
func ValidateUpdateItems(items []UpdateItem) error {
	n := 0
	for _, it := range items {
		if v, ok := it.Input.IsDefault.Get(); ok && v {
			n++
		}
	}
	if n > 1 {
		return invalid(errcode.Update, fmt.Sprintf("%d artifact storages are made the default: at most one", n))
	}
	return nil
}

// HasNamespaces is the conflict of a purge of a storage that still has namespaces.
func HasNamespaces() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("the artifact storage still has storage namespaces: purge them first")
}

// CredentialMissing is the error of a credential that does not exist or whose purge is
// requested.
func CredentialMissing(op errcode.Operation) error {
	return invalid(op, "the credential does not exist")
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
