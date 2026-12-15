package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// PublicSearch is the PublicReader of a search of rows. The statement is the scoped search of
// the Spec of Searcher with the public singleton as its scope, so a row of another scope is
// not read whatever Query holds. Query carries the caller's condition, order and page.
type PublicSearch[T any] struct {
	Searcher *search.Searcher[T]
	Op       rbac.Operation
	Target   db.ReadTarget
	Query    search.Query
}

// ReadPublicSearch runs a PublicSearch with ReadPublic.
func ReadPublicSearch[T any](ctx context.Context, env Env, s PublicSearch[T]) (query.Result[T], error) {
	return ReadPublic(ctx, env, s)
}

// Operation is the READ of the search.
func (s PublicSearch[T]) Operation() rbac.Operation { return s.Op }

// ReadTarget is the read target of the search.
func (s PublicSearch[T]) ReadTarget() db.ReadTarget { return s.Target }

// Read searches the public scope.
func (s PublicSearch[T]) Read(ctx context.Context, tx pgx.Tx, public Public) (query.Result[T], error) {
	return s.Searcher.Scoped(ctx, tx, []entity.RuntimeID{public.Scope}, s.Query)
}
