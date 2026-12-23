package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The SignedIn functions make no permission decision: every signed-in user reads every row. Use
// them only for a catalog open to everyone, whose rows have no owner, no scope and no
// permission type (metric presets and their categories, the
// names of data sources). The rows of any other entity are read
// with Get, BulkGet and GlobalSearch.

// PublicSearchable is the Searchable of a catalog open to every signed-in user.
type PublicSearchable[In query.OffsetInput, T any] interface {
	Searchable[In, T]
	PublicSearchOp() rbac.Operation
}

// SignedInGet is Get for a catalog open to every signed-in user: no gate.
func SignedInGet[I pipeline.ID, T any](ctx context.Context, env Env, rows Rows[I, T], id I) (T, error) {
	return pipeline.ReadSignedIn(ctx, env.Pipeline, signedInGet[I, T]{rows: rows, id: id})
}

type signedInGet[I pipeline.ID, T any] struct {
	rows Rows[I, T]
	id   I
}

func (r signedInGet[I, T]) Operation() rbac.Operation { return r.rows.Ops().Get.Operation }

func (signedInGet[I, T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r signedInGet[I, T]) Read(ctx context.Context, tx pgx.Tx) (T, error) {
	return r.rows.Read(ctx, tx, r.id, errcode.Read)
}

// SignedInBulkGet is BulkGet for a catalog open to every signed-in user: no gate. A row that
// does not exist is in Failed.
func SignedInBulkGet[I pipeline.ID, T any](ctx context.Context, env Env, rows Rows[I, T], list []I) (query.Partial[I, T], error) {
	if err := rows.ValidateIDs(errcode.Read, list); err != nil {
		return query.Partial[I, T]{}, err
	}
	return pipeline.ReadSignedInBulk(ctx, env.Pipeline, signedInBulkGet[I, T]{rows: rows, ids: list})
}

type signedInBulkGet[I pipeline.ID, T any] struct {
	rows Rows[I, T]
	ids  []I
}

func (r signedInBulkGet[I, T]) Operation() rbac.Operation { return r.rows.Ops().BulkGet.Operation }

func (signedInBulkGet[I, T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r signedInBulkGet[I, T]) Items() []I { return r.ids }

func (r signedInBulkGet[I, T]) Read(ctx context.Context, tx pgx.Tx, id I) (T, error) {
	return r.rows.Read(ctx, tx, id, errcode.Read)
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
