// Package containerregistry holds the container registry server as the layers exchange it
// and its rules: the input checks, the operations the gate decides and the search filter.
package containerregistry

import (
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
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

// Registry is a container registry server.
type Registry struct {
	ID           entity.ContainerRegistryID
	RegistryName string
	URL          string
	SslVerify    bool
	// Type is the name of the entity extension of the server.
	Type     string
	Settings entityext.Settings
	// State is ready, or purging which the worker sets.
	State lifecycle.State
	// DesiredState is the purge request, lifecycle.NoRequest while there is none.
	DesiredState lifecycle.DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a container registry server.
func Type() entity.Type { return entity.ContainerRegistryKind{}.Type() }

// Types are the types of the container registry servers.
func Types() []string {
	return []string{"docker", "harbor", "harbor2", "github", "gitlab", "ecr", "ecr-public", "local", "ocp"}
}

// CreateInput is the input of a create.
type CreateInput struct {
	RegistryName string
	URL          string
	Type         string
	Settings     entityext.Settings
	// SslVerify is true when nil.
	SslVerify *bool
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := checkLength(errcode.Create, "registry_name", in.RegistryName, MaxNameLength); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "url", in.URL, MaxURLLength); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "type", in.Type, MaxTypeLength); err != nil {
		return err
	}
	if !slices.Contains(Types(), in.Type) {
		return invalid(errcode.Create, fmt.Sprintf("%q is not a type of a container registry", in.Type))
	}
	return CheckServerSettings(errcode.Create, in.Type, in.Settings)
}

// UpdateInput is the input of an update. A field left out stays. The type does not change.
type UpdateInput struct {
	RegistryName patch.Value[string]
	URL          patch.Value[string]
	SslVerify    patch.Value[bool]
	Settings     patch.Value[entityext.Settings]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.RegistryName.IsOmitted() && in.URL.IsOmitted() && in.SslVerify.IsOmitted() && in.Settings.IsOmitted()
}

// Validate checks the input. No field is cleared.
func (in UpdateInput) Validate() error {
	if in.RegistryName.IsNull() || in.URL.IsNull() || in.SslVerify.IsNull() || in.Settings.IsNull() {
		return invalid(errcode.Update, "a field of a container registry cannot be null")
	}
	if v, ok := in.RegistryName.Get(); ok {
		if err := checkLength(errcode.Update, "registry_name", v, MaxNameLength); err != nil {
			return err
		}
	}
	if v, ok := in.URL.Get(); ok {
		return checkLength(errcode.Update, "url", v, MaxURLLength)
	}
	return nil
}

// UpdateItem is one server of a partial bulk update.
type UpdateItem struct {
	ID    entity.ContainerRegistryID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ContainerRegistryID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// Conflicts are the conflicts a request on a server whose purge is requested answers.
func Conflicts() lifecycle.Conflicts { return lifecycle.New(Type()) }

// CheckUpdatable returns a conflict for a server whose purge is requested or under way.
func CheckUpdatable(state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return Conflicts().Update()
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each server once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ContainerRegistryID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no container registry is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d container registries are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ContainerRegistryID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("container registry %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func checkLength(op errcode.Operation, field, v string, limit int) error {
	if n := utf8.RuneCountInString(v); n < 1 || n > limit {
		return invalid(op, fmt.Sprintf("%s has %d characters, not between 1 and %d", field, n, limit))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
