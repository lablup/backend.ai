package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Export is one export of the global search of In: the rows of the search, the input, the
// operation of the audit entry of a successful export and what the entry describes.
type Export[In query.OffsetInput, T any] struct {
	Rows    Searchable[In, T]
	In      In
	Op      rbac.Operation
	Request export.Request
}

// GlobalExport streams the rows of the whole table that the global search of x.In matches to sink,
// in the order of the search, with the gate of the search. It reads from the standby when the
// standby replayed the write positions of the request.
func GlobalExport[In query.OffsetInput, T any](ctx context.Context, env Env, x Export[In, T], sink export.Sink[T]) error {
	return pipeline.ReadStream(ctx, env.Pipeline, exportRead[In, T]{x: x}, sink)
}

type exportRead[In query.OffsetInput, T any] struct{ x Export[In, T] }

func (r exportRead[In, T]) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: r.x.Rows.SearchOp()}
}

func (exportRead[In, T]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r exportRead[In, T]) ExportOperation() rbac.Operation { return r.x.Op }

func (r exportRead[In, T]) Request() export.Request { return r.x.Request }

func (r exportRead[In, T]) Open(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (export.Stream[T], error) {
	q, err := r.x.Rows.SearchQuery(r.x.In)
	if err != nil {
		return nil, err
	}
	s, err := r.x.Rows.Searcher().GlobalStream(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	return s, nil
}
