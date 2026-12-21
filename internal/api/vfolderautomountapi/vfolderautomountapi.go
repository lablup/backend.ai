package vfolderautomountapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

// Ops are the operations of the vfolder auto mount the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[vfolderautomount.CreateInput, vfolderautomount.AutoMount]
	capability.Getter[entity.VFolderAutoMountID, vfolderautomount.AutoMount]
	capability.Updater[entity.VFolderAutoMountID, vfolderautomount.UpdateInput, vfolderautomount.UpdateItem, vfolderautomount.AutoMount]
	capability.SoftDeleter[entity.VFolderAutoMountID, vfolderautomount.AutoMount]
	capability.Purger[entity.VFolderAutoMountID, vfolderautomount.AutoMount]
	capability.GlobalOffsetSearcher[vfolderautomount.SearchInput, vfolderautomount.AutoMount]
	// PartialBulkCreate creates each item; a failed item is in Failed with its index.
	PartialBulkCreate(ctx context.Context, items []vfolderautomount.CreateInput) (query.Partial[int, vfolderautomount.AutoMount], error)
	// ScopedSearch searches the auto mounts of the projects, users and vfolders of the scope.
	ScopedSearch(ctx context.Context, scope vfolderautomount.Scope, in vfolderautomount.SearchInput) (query.Result[vfolderautomount.AutoMount], error)
	// ListUnder reads the auto mounts of one project, user or vfolder. A parent in which the
	// acting user lacks the bit has an empty page, not an error.
	ListUnder(ctx context.Context, scope vfolderautomount.Scope, in vfolderautomount.SearchInput) (query.Result[vfolderautomount.AutoMount], error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(vfolderautomount.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(vfolderautomount.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
