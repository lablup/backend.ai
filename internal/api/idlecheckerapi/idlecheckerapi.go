// Package idlecheckerapi holds the operations of the idle checker the REST handler and the
// GraphQL resolver call.
package idlecheckerapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the idle checker the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[idlechecker.CreateInput, idlechecker.IdleChecker]
	capability.Getter[entity.IdleCheckerID, idlechecker.IdleChecker]
	capability.Updater[entity.IdleCheckerID, idlechecker.UpdateInput, idlechecker.UpdateItem, idlechecker.IdleChecker]
	capability.Purger[entity.IdleCheckerID, idlechecker.IdleChecker]
	capability.GlobalOffsetSearcher[idlechecker.SearchInput, idlechecker.IdleChecker]

	// Types lists the checker types with the JSON schema of their settings.
	Types(ctx context.Context) ([]entityext.Description, error)

	// Link binds a checker to a scope. Unlink, Enable and Disable change one binding and the
	// partial bulk forms change each pair of a scope type.
	Link(ctx context.Context, pair idlechecker.Pair, enabled bool) (idlechecker.Binding, error)
	Unlink(ctx context.Context, pair idlechecker.Pair) (idlechecker.Binding, error)
	Enable(ctx context.Context, pair idlechecker.Pair) (idlechecker.Binding, error)
	Disable(ctx context.Context, pair idlechecker.Pair) (idlechecker.Binding, error)
	PartialBulkUnlink(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair) (query.Partial[idlechecker.Pair, idlechecker.Binding], error)
	PartialBulkEnable(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair) (query.Partial[idlechecker.Pair, idlechecker.Binding], error)
	PartialBulkDisable(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair) (query.Partial[idlechecker.Pair, idlechecker.Binding], error)

	// ListUnderScopes reads one page of the bindings under each scope of one type, empty for a
	// scope the caller may not read in.
	ListUnderScopes(ctx context.Context, in idlechecker.ScopeListInput) ([]idlechecker.ScopeList, error)

	// ListSessionChecks reads one page of the checks under each session. ExcludeSessions and
	// IncludeSessions set the check of each pair.
	ListSessionChecks(ctx context.Context, in idlechecker.SessionCheckListInput) (idlechecker.SessionCheckLists, error)
	ExcludeSessions(ctx context.Context, pairs []idlechecker.SessionPair) (query.Partial[idlechecker.SessionPair, idlechecker.SessionCheck], error)
	IncludeSessions(ctx context.Context, pairs []idlechecker.SessionPair) (query.Partial[idlechecker.SessionPair, idlechecker.SessionCheck], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(idlechecker.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(idlechecker.Type(), op, errcode.InvalidInput).WithMsg(msg)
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
