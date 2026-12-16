// Package bootstrapscriptapi is what the REST and GraphQL sides of the bootstrap script share:
// the operations they call and the errors of a request the schema cannot state.
package bootstrapscriptapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// Ops are the operations of the bootstrap script the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	Create(ctx context.Context, in bootstrapscript.CreateInput) (bootstrapscript.Script, error)
	Get(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error)
	BulkGet(ctx context.Context, ids []entity.BootstrapScriptID) (query.Partial[entity.BootstrapScriptID, bootstrapscript.Script], error)
	BulkGetRevisions(ctx context.Context, ids []entity.BootstrapScriptRevisionID) (query.Partial[entity.BootstrapScriptRevisionID, bootstrapscript.Revision], error)
	AddRevision(ctx context.Context, id entity.BootstrapScriptID, in bootstrapscript.RevisionInput) (bootstrapscript.Revision, error)
	SwitchDefault(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error)
	UnsetDefault(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error)
	Purge(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error)
	ScopedSearch(ctx context.Context, users []entity.UserID, in bootstrapscript.SearchInput) (query.Result[bootstrapscript.Script], error)
	SearchRevisions(ctx context.Context, id entity.BootstrapScriptID, in bootstrapscript.RevisionSearchInput) (query.Result[bootstrapscript.Revision], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(bootstrapscript.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// Users turns the ids of a scope into the users of a search. At least one id is needed.
func Users(ids []entity.UserID) ([]entity.UserID, error) {
	if len(ids) == 0 {
		return nil, errcode.NewEntity(bootstrapscript.Type(), errcode.Search, errcode.InvalidInput).WithMsg("the scope names no id")
	}
	return ids, nil
}

// MyUsers is the scope of the acting user, the scope of the search of the scripts of the caller.
func MyUsers(ctx context.Context) ([]entity.UserID, error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, errcode.NewEntity(bootstrapscript.Type(), errcode.Search, errcode.Unauthorized).WithMsg("no acting user")
	}
	return []entity.UserID{acting.ID}, nil
}
