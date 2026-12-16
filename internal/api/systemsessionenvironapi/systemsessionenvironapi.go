// Package systemsessionenvironapi is what the REST and GraphQL sides of the system session
// environ share: the operations they call and the errors of a request the schema cannot state.
package systemsessionenvironapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
)

// Environ is the shortened name of the row type.
type Environ = systemsessionenviron.SystemSessionEnviron

// Ops are the operations of the system session environ the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	Create(ctx context.Context, in systemsessionenviron.CreateInput) (Environ, error)
	PublicCreate(ctx context.Context, in systemsessionenviron.PublicInput) (Environ, error)
	Get(ctx context.Context, id entity.SystemSessionEnvironID) (Environ, error)
	BulkGet(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, Environ], error)
	Update(ctx context.Context, id entity.SystemSessionEnvironID, in systemsessionenviron.UpdateInput) (Environ, error)
	SoftDelete(ctx context.Context, id entity.SystemSessionEnvironID) (Environ, error)
	Restore(ctx context.Context, id entity.SystemSessionEnvironID) (Environ, error)
	Purge(ctx context.Context, id entity.SystemSessionEnvironID) (Environ, error)
	PartialBulkSoftDelete(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, Environ], error)
	PartialBulkRestore(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, Environ], error)
	PartialBulkPurge(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, Environ], error)
	GlobalSearch(ctx context.Context, in systemsessionenviron.SearchInput) (query.Result[Environ], error)
	ScopedSearch(ctx context.Context, scopes []systemsessionenviron.Scope, in systemsessionenviron.SearchInput) (query.Result[Environ], error)
	PublicSearch(ctx context.Context, in systemsessionenviron.SearchInput) (query.Result[Environ], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(systemsessionenviron.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// Scopes turns the id lists of a scope into the scopes of a search. At least one id is needed.
func Scopes(domains []entity.DomainID, projects []entity.ProjectID) ([]systemsessionenviron.Scope, error) {
	out := make([]systemsessionenviron.Scope, 0, len(domains)+len(projects))
	for _, id := range domains {
		out = append(out, systemsessionenviron.DomainScope(id))
	}
	for _, id := range projects {
		out = append(out, systemsessionenviron.ProjectScope(id))
	}
	if len(out) == 0 {
		return nil, errcode.NewEntity(systemsessionenviron.Type(), errcode.Search, errcode.InvalidInput).WithMsg("the scope names no id")
	}
	return out, nil
}
