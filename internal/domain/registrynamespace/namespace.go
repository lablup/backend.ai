// Package registrynamespace holds the container registry namespace as the layers exchange it
// and its rules: the input checks, the operations the gate decides and the search filter.
package registrynamespace

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxNamespaceLength is the size of the `namespace` column in characters.
const MaxNamespaceLength = 255

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// Namespace is a container registry namespace.
type Namespace struct {
	ID         entity.ContainerRegistryNamespaceID
	RegistryID entity.ContainerRegistryID
	// Namespace is empty for a registry that has no namespace.
	Namespace string
	Settings  entityext.Settings
	// HasWebhookSecret reports whether a webhook secret is issued. The secret is never read.
	HasWebhookSecret bool
	IsGlobal         bool
	// State is ready, or purging which the worker sets.
	State lifecycle.State
	// DesiredState is the purge request, lifecycle.NoRequest while there is none.
	DesiredState lifecycle.DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a container registry namespace.
func Type() entity.Type { return entity.ContainerRegistryNamespaceKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	RegistryID entity.ContainerRegistryID
	Namespace  string
	Settings   entityext.Settings
	// IsGlobal is true when nil.
	IsGlobal *bool
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	return checkNamespace(errcode.Create, in.Namespace)
}

// UpdateInput is the input of an update. A field left out stays.
type UpdateInput struct {
	Namespace patch.Value[string]
	Settings  patch.Value[entityext.Settings]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Namespace.IsOmitted() && in.Settings.IsOmitted() }

// Validate checks the input. No field is cleared.
func (in UpdateInput) Validate() error {
	if in.Namespace.IsNull() || in.Settings.IsNull() {
		return invalid(errcode.Update, "a field of a container registry namespace cannot be null")
	}
	if v, ok := in.Namespace.Get(); ok {
		return checkNamespace(errcode.Update, v)
	}
	return nil
}

// UpdateItem is one namespace of a partial bulk update.
type UpdateItem struct {
	ID    entity.ContainerRegistryNamespaceID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ContainerRegistryNamespaceID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// IsGlobalInput is the input of the change of is_global.
type IsGlobalInput struct {
	IsGlobal bool
}

// IsEmpty reports whether the input changes nothing: it always sets a value.
func (IsGlobalInput) IsEmpty() bool { return false }

// Validate checks the input.
func (IsGlobalInput) Validate() error { return nil }

// IsGlobalItem is one namespace of a change of is_global.
type IsGlobalItem struct {
	ID    entity.ContainerRegistryNamespaceID
	Input IsGlobalInput
}

// ItemID returns ID.
func (it IsGlobalItem) ItemID() entity.ContainerRegistryNamespaceID { return it.ID }

// ItemInput returns Input.
func (it IsGlobalItem) ItemInput() IsGlobalInput { return it.Input }

// Conflicts are the conflicts a request on a namespace whose purge is requested answers.
func Conflicts() lifecycle.Conflicts { return lifecycle.New(Type()) }

// CheckUpdatable returns a conflict for a namespace whose purge is requested or under way.
func CheckUpdatable(state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return Conflicts().Update()
	}
	return nil
}

// CheckRegistryAccepts returns a conflict for a create under a server whose purge is
// requested or under way.
func CheckRegistryAccepts(state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg("the container registry is purged")
	}
	return nil
}

// RegistryNotFound is the error of a create under a server that does not exist.
func RegistryNotFound() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.NotFound).WithMsg("the container registry does not exist")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each namespace once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ContainerRegistryNamespaceID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no container registry namespace is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d namespaces are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ContainerRegistryNamespaceID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("container registry namespace %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func checkNamespace(op errcode.Operation, v string) error {
	if n := utf8.RuneCountInString(v); n > MaxNamespaceLength {
		return invalid(op, fmt.Sprintf("namespace has %d characters, over the limit %d", n, MaxNamespaceLength))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
