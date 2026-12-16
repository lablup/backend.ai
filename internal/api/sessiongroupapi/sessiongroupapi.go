// Package sessiongroupapi is what the REST and GraphQL sides of the session group share: the
// operations they call and the errors of a request the schema cannot state.
package sessiongroupapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

// Ops are the operations of the session group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	Create(ctx context.Context, in sessiongroup.CreateInput) (sessiongroup.SessionGroup, error)
	Get(ctx context.Context, id entity.SessionGroupID) (sessiongroup.SessionGroup, error)
	BulkGet(ctx context.Context, ids []entity.SessionGroupID) (query.Partial[entity.SessionGroupID, sessiongroup.SessionGroup], error)
	Update(ctx context.Context, id entity.SessionGroupID, in sessiongroup.UpdateInput) (sessiongroup.SessionGroup, error)
	Purge(ctx context.Context, id entity.SessionGroupID) (sessiongroup.SessionGroup, error)
	PartialBulkPurge(ctx context.Context, ids []entity.SessionGroupID) (query.Partial[entity.SessionGroupID, sessiongroup.SessionGroup], error)
	GlobalSearch(ctx context.Context, in sessiongroup.SearchInput) (query.Result[sessiongroup.SessionGroup], error)
	ScopedSearch(ctx context.Context, scopes []sessiongroup.Scope, in sessiongroup.SearchInput) (query.Result[sessiongroup.SessionGroup], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(sessiongroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// UnsupportedSessionsFilter is the message of a filter on the sessions of a group.
const UnsupportedSessionsFilter = "the sessions filter of a session group is not supported"

// Scopes turns the id lists of a scope into the scopes of a search. At least one id is
// needed, and an id is of one list.
func Scopes(domains, projects, users []entity.RuntimeID) ([]sessiongroup.Scope, error) {
	out := make([]sessiongroup.Scope, 0, len(domains)+len(projects)+len(users))
	for _, id := range domains {
		out = append(out, sessiongroup.Scope{Kind: sessiongroup.ScopeDomain, ID: id})
	}
	for _, id := range projects {
		out = append(out, sessiongroup.Scope{Kind: sessiongroup.ScopeProject, ID: id})
	}
	for _, id := range users {
		out = append(out, sessiongroup.Scope{Kind: sessiongroup.ScopeUser, ID: id})
	}
	if len(out) == 0 {
		return nil, errcode.NewEntity(sessiongroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg("the scope names no id")
	}
	return out, nil
}
