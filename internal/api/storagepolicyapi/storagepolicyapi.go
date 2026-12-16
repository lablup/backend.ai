// Package storagepolicyapi holds the operations of the storage policy the REST handler and the
// GraphQL resolvers call.
package storagepolicyapi

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
)

// Ops are the operations of the storage policy the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[storagepolicy.CreateInput, storagepolicy.StoragePolicy]
	capability.Getter[entity.StoragePolicyID, storagepolicy.StoragePolicy]
	capability.Updater[entity.StoragePolicyID, storagepolicy.UpdateInput, storagepolicy.UpdateItem, storagepolicy.StoragePolicy]
	capability.Purger[entity.StoragePolicyID, storagepolicy.StoragePolicy]
	capability.GlobalOffsetSearcher[storagepolicy.SearchInput, storagepolicy.StoragePolicy]
	capability.GlobalAggregator[storagepolicy.AggregateInput]
	// ScopedSearch searches the storage policies the users, projects and domains of scopes use.
	ScopedSearch(ctx context.Context, scopes []entity.RuntimeID, in storagepolicy.SearchInput) (query.Result[storagepolicy.StoragePolicy], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(storagepolicy.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
		return nil, errcode.NewEntity(storagepolicy.Type(), errcode.Search, errcode.InvalidInput).
			WithMsg("the scope names no user, project or domain")
	}
	return out, nil
}

// PermissionName is the name of a permission in the REST and GraphQL schemas, in lower case
// (the GraphQL enum is its upper case).
func PermissionName(p storagepolicy.Permission) string {
	switch p {
	case storagepolicy.PermissionCreateVFolder:
		return "create"
	case storagepolicy.PermissionModifyVFolder:
		return "modify"
	case storagepolicy.PermissionDeleteVFolder:
		return "delete"
	case storagepolicy.PermissionMountInSession:
		return "mount_in_session"
	case storagepolicy.PermissionUploadFile:
		return "upload_file"
	case storagepolicy.PermissionDownloadFile:
		return "download_file"
	case storagepolicy.PermissionInviteOthers:
		return "invite_others"
	case storagepolicy.PermissionSetUserSpecificPermission:
		return "set_user_perm"
	}
	return string(p)
}

// ParsePermission turns the name of a permission in the schemas into the permission. A name
// that no permission has is invalid input.
func ParsePermission(op errcode.Operation, name string) (storagepolicy.Permission, error) {
	for _, p := range storagepolicy.Permissions() {
		if PermissionName(p) == name {
			return p, nil
		}
	}
	return "", errcode.NewEntity(storagepolicy.Type(), op, errcode.InvalidInput).WithMsg("unknown permission " + name)
}

// ParsePermissions is ParsePermission for a list. A nil list stays nil.
func ParsePermissions(op errcode.Operation, names []string) ([]storagepolicy.Permission, error) {
	if names == nil {
		return nil, nil
	}
	out := make([]storagepolicy.Permission, len(names))
	for i, n := range names {
		p, err := ParsePermission(op, n)
		if err != nil {
			return nil, err
		}
		out[i] = p
	}
	return out, nil
}

// PermissionNames is PermissionName for a list.
func PermissionNames(ps []storagepolicy.Permission) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = PermissionName(p)
	}
	return out
}
