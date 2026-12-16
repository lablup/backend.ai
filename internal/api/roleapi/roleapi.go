package roleapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/role"
)

// Ops are the operations of the role the API calls. The store methods document the permission
// and the failures of each.
type Ops interface {
	capability.Creator[role.CreateInput, role.Role]
	capability.Getter[entity.RoleID, role.Role]
	capability.Updater[entity.RoleID, role.UpdateInput, role.UpdateItem, role.Role]
	capability.SoftDeleter[entity.RoleID, role.Role]
	capability.Purger[entity.RoleID, role.Role]
	capability.GlobalOffsetSearcher[role.SearchInput, role.Role]
	// ListByPreset reads one page of the roles made from each role preset.
	ListByPreset(ctx context.Context, in role.PresetRolesInput) (role.PresetRolesLists, error)
	capability.ScopedOffsetSearcher[role.Scope, role.SearchInput, role.Role]
	capability.GlobalCursorSearcher[role.CursorInput, role.CursorPage]
	capability.GlobalAggregator[role.AggregateInput]
}

// UserOps are the operations of the relation of roles and users the API calls. A link of a pair
// that is granted already is a conflict, and an unlink or a read of a pair that is not granted
// is not found.
type UserOps interface {
	// Link, Unlink and the partial bulk forms answer the relation with its grantor and time.
	Link(ctx context.Context, pair role.UserPair) (role.RoleUser, error)
	Unlink(ctx context.Context, pair role.UserPair) (role.RoleUser, error)
	BulkGet(ctx context.Context, pairs []role.UserPair) (query.Partial[role.UserPair, role.RoleUser], error)
	PartialBulkLink(ctx context.Context, pairs []role.UserPair) (query.Partial[role.UserPair, role.RoleUser], error)
	PartialBulkUnlink(ctx context.Context, pairs []role.UserPair) (query.Partial[role.UserPair, role.RoleUser], error)
	capability.GlobalOffsetSearcher[role.UserSearchInput, role.RoleUser]
	capability.ScopedOffsetSearcher[role.UserScope, role.UserSearchInput, role.RoleUser]
	// ListByRole reads one page of the relations under each role.
	ListByRole(ctx context.Context, in role.UserListInput) (role.UserLists, error)
	// MySearch searches the relations of the acting user.
	MySearch(ctx context.Context, in role.UserSearchInput) (query.Result[role.RoleUser], error)
}

// Stores are the stores the API of the role calls.
type Stores struct {
	Roles Ops
	Users UserOps
}

// UnsupportedRelationFilter is the message of a filter on the role preset of a role, which is
// not supported yet.
const UnsupportedRelationFilter = "the filter on the role preset of a role is not supported"

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(role.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(role.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
