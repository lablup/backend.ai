package userapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// Ops are the operations of the user the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[user.CreateInput, user.User]
	capability.Getter[entity.UserID, user.User]
	capability.Updater[entity.UserID, user.UpdateInput, user.UpdateItem, user.User]
	capability.SoftDeleter[entity.UserID, user.User]
	capability.Purger[entity.UserID, user.User]
	capability.GlobalOffsetSearcher[user.SearchInput, user.User]
	capability.ScopedOffsetSearcher[user.Scope, user.SearchInput, user.User]
	capability.ParentLister[user.Scope, user.SearchInput, user.User]
	capability.GlobalCursorSearcher[user.CursorInput, user.CursorPage]
	capability.GlobalExporter[user.ExportInput, user.User]
	capability.ScopedExporter[user.Scope, user.ExportInput, user.User]
	capability.GlobalAggregator[user.AggregateInput]
	// PartialBulkCreate creates each item; a failed item is in Failed with its index.
	PartialBulkCreate(ctx context.Context, items []user.CreateInput) (query.Partial[int, user.User], error)
	// UnblockLogin deletes the failed login records of a user and returns the user.
	UnblockLogin(ctx context.Context, id entity.UserID) (user.User, error)
	// UpdateMy changes the full name and the allowed client IPs of the acting user.
	UpdateMy(ctx context.Context, in user.MyUpdateInput) (user.User, error)
	// ResourceGroupAssignmentLists reads the resource group assignments of each user.
	ResourceGroupAssignmentLists(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, resourcegroup.UserAssignmentList], error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(user.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(user.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
