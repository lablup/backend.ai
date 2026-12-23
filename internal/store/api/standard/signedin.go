package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The SignedIn functions make no permission decision: every signed-in user reads every row. Use
// them only for a catalog open to everyone, whose rows have no owner, no scope and no
// permission type (metric presets and their categories, the names of data sources). The rows of any other entity are read
// with Get, BulkGet and GlobalSearch.

// PublicSearchable is the Searchable of a catalog open to every signed-in user.
type PublicSearchable[In query.OffsetInput, T any] interface {
	Searchable[In, T]
	PublicSearchOp() rbac.Operation
}

// SignedInSearch is GlobalSearch for a catalog open to every signed-in user: no gate.
func SignedInSearch[In query.OffsetInput, T any](ctx context.Context, env Env, rows PublicSearchable[In, T], in In) (query.Result[T], error) {
	return pipeline.ReadSignedIn(ctx, env.Pipeline, signedInSearch[In, T]{rows: rows, in: in})
}

type signedInSearch[In query.OffsetInput, T any] struct {
	rows PublicSearchable[In, T]
	in   In
}

func (r signedInSearch[In, T]) Operation() rbac.Operation { return r.rows.PublicSearchOp() }

func (signedInSearch[In, T]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r signedInSearch[In, T]) Read(ctx context.Context, tx pgx.Tx) (query.Result[T], error) {
	return searchPage[In, T](ctx, tx, r.rows, r.in)
}
