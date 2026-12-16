// Package storageprofileapi holds the operations of the storage profile the REST handler and the
// GraphQL resolvers call.
package storageprofileapi

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
)

// Ops are the operations of the storage profile the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[storageprofile.CreateInput, storageprofile.StorageProfile]
	capability.Getter[entity.StorageProfileID, storageprofile.StorageProfile]
	capability.Updater[entity.StorageProfileID, storageprofile.UpdateInput, storageprofile.UpdateItem, storageprofile.StorageProfile]
	capability.Purger[entity.StorageProfileID, storageprofile.StorageProfile]
	capability.GlobalOffsetSearcher[storageprofile.SearchInput, storageprofile.StorageProfile]
	capability.GlobalAggregator[storageprofile.AggregateInput]
	// ScopedSearch searches the storage profiles the users, projects and domains of scopes use.
	ScopedSearch(ctx context.Context, scopes []entity.RuntimeID, in storageprofile.SearchInput) (query.Result[storageprofile.StorageProfile], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(storageprofile.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

// Scopes returns the scopes of a scoped search: the users, then the projects, then the
// domains. A request that names none is invalid input.
func Scopes(users, projects, domains []uuid.UUID) ([]entity.RuntimeID, error) {
	out := make([]entity.RuntimeID, 0, len(users)+len(projects)+len(domains))
	for _, id := range users {
		out = append(out, entity.NewID[entity.UserKind](id).Runtime())
	}
	for _, id := range projects {
		out = append(out, entity.NewID[entity.ProjectKind](id).Runtime())
	}
	for _, id := range domains {
		out = append(out, entity.NewID[entity.DomainKind](id).Runtime())
	}
	if len(out) == 0 {
		return nil, errcode.NewEntity(storageprofile.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("the scope names no user, project or domain")
	}
	return out, nil
}

// MountName is the name of a mount permission in the REST and GraphQL schemas, in lower case
// (the GraphQL enum is its upper case).
func MountName(m storageprofile.MountPermission) string {
	switch m {
	case storageprofile.MountNone:
		return "none"
	case storageprofile.MountReadOnly:
		return "read_only"
	case storageprofile.MountReadWrite:
		return "read_write"
	}
	return string(m)
}

// ParseMount turns the name of a mount permission in the schemas into the mount permission. A
// name that no mount permission has is invalid input.
func ParseMount(op errcode.Operation, name string) (storageprofile.MountPermission, error) {
	for _, m := range []storageprofile.MountPermission{storageprofile.MountNone, storageprofile.MountReadOnly, storageprofile.MountReadWrite} {
		if MountName(m) == name {
			return m, nil
		}
	}
	return "", errcode.NewEntity(storageprofile.Type(), op, errcode.InvalidInput).WithMsg("unknown mount permission " + name)
}

// InvalidInput is the invalid input error of op with msg.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(storageprofile.Type(), op, errcode.InvalidInput).WithMsg(msg)
}
