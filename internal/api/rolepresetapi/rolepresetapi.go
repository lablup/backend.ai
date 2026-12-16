// Package rolepresetapi holds what the REST handlers and the GraphQL resolvers of the role
// preset share: the interface of the store operations they call and the helpers of their errors.
package rolepresetapi

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

// Ops are the operations of the role preset the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[rolepreset.CreateInput, rolepreset.RolePreset]
	capability.Getter[entity.RolePresetID, rolepreset.RolePreset]
	capability.Updater[entity.RolePresetID, rolepreset.UpdateInput, rolepreset.UpdateItem, rolepreset.RolePreset]
	capability.SoftDeleter[entity.RolePresetID, rolepreset.RolePreset]
	capability.Purger[entity.RolePresetID, rolepreset.RolePreset]
	capability.GlobalOffsetSearcher[rolepreset.SearchInput, rolepreset.RolePreset]
	AddPermissions(ctx context.Context, id entity.RolePresetID, items []rolepreset.PermissionItem) (rolepreset.AddResult, error)
	RemovePermissions(ctx context.Context, ids []uuid.UUID) (rolepreset.RemoveResult, error)
	ReplacePermissions(ctx context.Context, id entity.RolePresetID, items []rolepreset.PermissionItem, expected *time.Time) (rolepreset.RolePreset, error)
	ListPermissions(ctx context.Context, in rolepreset.PermissionListInput) (rolepreset.PermissionLists, error)
	SearchPermissions(ctx context.Context, scopes []entity.RolePresetID, in rolepreset.PermissionSearchInput) (query.Result[rolepreset.PermissionPreset], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(rolepreset.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
