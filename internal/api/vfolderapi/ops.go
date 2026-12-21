package vfolderapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// Ops are the operations of the vfolder the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[entity.VFolderID, vfolder.VFolder]
	capability.Creator[vfolder.CreateInput, vfolder.VFolder]
	capability.Updater[entity.VFolderID, vfolder.UpdateInput, vfolder.UpdateItem, vfolder.VFolder]
	capability.SoftDeleter[entity.VFolderID, vfolder.VFolder]
	capability.GlobalOffsetSearcher[vfolder.SearchInput, vfolder.VFolder]
	// BulkGet reads each vfolder of ids.
	BulkGet(ctx context.Context, ids []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error)
	// ListSessions reads one page of the sessions that mount the vfolder under the READ of the vfolder.
	ListSessions(ctx context.Context, id entity.VFolderID, in session.SearchInput) (query.Result[session.Session], error)
	// Purge requests the permanent deletion of a soft deleted vfolder.
	Purge(ctx context.Context, id entity.VFolderID, opts vfolder.PurgeOptions) (vfolder.VFolder, error)
	// PartialBulkPurge requests the purge of each vfolder of ids with the same options.
	PartialBulkPurge(ctx context.Context, ids []entity.VFolderID, opts vfolder.PurgeOptions) (query.Partial[entity.VFolderID, vfolder.VFolder], error)
	// PartialBulkCreate creates each item; a failed item is in Failed with its index.
	PartialBulkCreate(ctx context.Context, items []vfolder.CreateInput) (query.Partial[int, vfolder.VFolder], error)
	// PartialBulkUpdate updates each item.
	PartialBulkUpdate(ctx context.Context, items []vfolder.UpdateItem) (query.Partial[entity.VFolderID, vfolder.VFolder], error)
	// Clone makes a personal vfolder of the caller from a source.
	Clone(ctx context.Context, in vfolder.CloneInput) (vfolder.VFolder, error)
	// ScopedSearch searches the vfolders of the domains, projects and users of the scope.
	ScopedSearch(ctx context.Context, scope vfolder.Scope, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error)
	// ListUnder reads the vfolders of one domain, project or user. A parent in which the acting
	// user lacks the bit has an empty page, not an error.
	ListUnder(ctx context.Context, scope vfolder.Scope, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error)
	// MySearch searches the vfolders of the caller.
	MySearch(ctx context.Context, in vfolder.SearchInput) (query.Result[vfolder.VFolder], error)
	// GlobalAggregate counts the vfolders in total and for each group.
	GlobalAggregate(ctx context.Context, in vfolder.AggregateInput) (query.AggregateResult, error)
	// PutMountPolicy sets the mount permission of one user on a vfolder.
	PutMountPolicy(ctx context.Context, in vfolder.MountPolicyInput) (vfolder.MountPolicy, error)
	// PurgeMountPolicy removes the mount policy of one user on a vfolder.
	PurgeMountPolicy(ctx context.Context, id entity.VFolderID, user entity.UserID) (vfolder.MountPolicy, error)
	// ListMountPolicies returns one page of the mount policies of a vfolder.
	ListMountPolicies(ctx context.Context, id entity.VFolderID, page query.Page) (query.Result[vfolder.MountPolicy], error)
}

// FileTokenOps issues the file token of a vfolder.
type FileTokenOps interface {
	// Issue signs a token for the operations of the input on the vfolder. It needs the READ of
	// the vfolder for an operation that reads files and the UPDATE for one that changes them.
	Issue(ctx context.Context, id entity.VFolderID, in vfolder.FileTokenInput) (vfolder.FileToken, error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(vfolder.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(vfolder.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedIncludeEmpty is the message of a group with include_empty set, which is not
// supported yet.
const UnsupportedIncludeEmpty = "include_empty is not supported"

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
