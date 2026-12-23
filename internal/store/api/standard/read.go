package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Get reads one row, from the primary (BEP-1094: a single get reads the primary).
func Get[I pipeline.ID, T any](ctx context.Context, env Env, rows Rows[I, T], id I) (T, error) {
	return pipeline.Read(ctx, env.Pipeline, getRead[I, T]{rows: rows, id: id})
}

type getRead[I pipeline.ID, T any] struct {
	rows Rows[I, T]
	id   I
}

func (r getRead[I, T]) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: r.rows.Ops().Get, ID: r.id.Runtime()}
}

func (getRead[I, T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead[I, T]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (T, error) {
	return r.rows.Read(ctx, tx, r.id, errcode.Read)
}

// BulkGet reads each row of ids. A row the acting user cannot read or that does not exist
// is in Failed. It reads from the primary (BEP-1094: `nodes` reads the primary). Rows that
// implement BulkRows are read with one ReadMany for the request, not one Read for each id.
func BulkGet[I pipeline.ID, T any](ctx context.Context, env Env, rows Rows[I, T], list []I) (query.Partial[I, T], error) {
	if err := rows.ValidateIDs(errcode.Read, list); err != nil {
		return query.Partial[I, T]{}, err
	}
	return pipeline.ReadBulk(ctx, env.Pipeline, &bulkGet[I, T]{ids: list, rows: rows})
}

// ids is the items of a bulk request on entities: each item is one row.
type ids[I pipeline.ID] []I

func (d ids[I]) Items() []I { return d }

func (ids[I]) Targets(id I) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} }

type bulkGet[I pipeline.ID, T any] struct {
	ids[I]
	rows Rows[I, T]
	// got holds what ReadMany read; it is nil until it read without an error.
	got map[I]T
}

func (r *bulkGet[I, T]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: r.rows.Ops().BulkGet, Kind: rbac.BulkEntities}
}

func (*bulkGet[I, T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *bulkGet[I, T]) Read(ctx context.Context, tx pgx.Tx, id I) (T, error) {
	many, ok := r.rows.(BulkRows[I, T])
	if !ok {
		return r.rows.Read(ctx, tx, id, errcode.Read)
	}
	// Read inside the savepoint of an item: a failure fails that item and the next one reads
	// again.
	if r.got == nil {
		got, err := many.ReadMany(ctx, tx, r.ids, errcode.Read)
		if err != nil {
			var zero T
			return zero, err
		}
		r.got = got
	}
	if v, ok := r.got[id]; ok {
		return v, nil
	}
	// Read answers an id with no row, so its error is that of a single read.
	return r.rows.Read(ctx, tx, id, errcode.Read)
}

// GlobalSearch searches the whole table. It reads from the standby when the standby replayed
// the write positions of the request (BEP-1094). When rows implement Filler, it fills the
// items of the page in the same transaction.
func GlobalSearch[In query.OffsetInput, T any](ctx context.Context, env Env, rows Searchable[In, T], in In) (query.Result[T], error) {
	return pipeline.Read(ctx, env.Pipeline, searchRead[In, T]{rows: rows, in: in})
}

type searchRead[In query.OffsetInput, T any] struct {
	rows Searchable[In, T]
	in   In
}

func (r searchRead[In, T]) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: r.rows.SearchOp()}
}

func (searchRead[In, T]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead[In, T]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[T], error) {
	return searchPage(ctx, tx, r.rows, r.in)
}

// searchPage reads one page of the whole table, and fills its items when rows implement Filler.
func searchPage[In query.OffsetInput, T any](ctx context.Context, tx pgx.Tx, rows Searchable[In, T], in In) (query.Result[T], error) {
	q, err := rows.SearchQuery(in)
	if err != nil {
		return query.Result[T]{}, err
	}
	res, err := rows.Searcher().Global(ctx, tx, q)
	if err != nil {
		return query.Result[T]{}, err
	}
	if f, ok := rows.(Filler[T]); ok && len(res.Items) > 0 {
		if err := f.Fill(ctx, tx, res.Items); err != nil {
			return query.Result[T]{}, err
		}
	}
	return res, nil
}
