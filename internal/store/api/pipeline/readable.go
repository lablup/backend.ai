package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ReadableReader is the body of ReadReadable.
type ReadableReader[T any] interface {
	ReadTarget() db.ReadTarget
	// Candidates returns the entities the search may return. It is not called for an acting
	// user that passes every decision. The set must be bounded: the gate decides every one.
	// For a large table list the ids page by page (project/readable.go idSearcher), and narrow
	// them with the filter of the search when it can.
	Candidates(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error)
	// Read answers the search from the rows in readable. With no readable entity it is
	// still called, and answers an empty page.
	Read(ctx context.Context, tx pgx.Tx, readable Readable) (T, error)
}

// ReadReadable runs a top-level search that returns the entities of op the acting user may
// read, with no parent scope. A superadmin and a monitor read every entity (Gate.Unrestricted).
// Any other user gets the candidates Gate.Bulk allows, so no entity it may read is an empty
// page and not an error. It records no audit entry.
func ReadReadable[T any](ctx context.Context, env Env, op rbac.BulkOp, r ReadableReader[T]) (T, error) {
	c := &call{env: env, op: op.Operation}
	body := &readableRead[T]{r: r, op: op}
	steps := chain{readCaller{}, readTx{target: r.ReadTarget()}, body}
	var zero T
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	return body.out, nil
}

type readableRead[T any] struct {
	r   ReadableReader[T]
	op  rbac.BulkOp
	out T
}

func (s *readableRead[T]) around(ctx context.Context, c *call, _ chain) error {
	all, err := c.env.Gate.Unrestricted(ctx, s.op.Operation)
	if err != nil {
		return err
	}
	readable := Readable{All: all}
	if !all {
		candidates, err := s.r.Candidates(ctx, c.tx)
		if err != nil {
			return err
		}
		if candidates = sortedUnique(candidates); len(candidates) > 0 {
			decision, err := c.env.Gate.Bulk(ctx, c.tx, s.op, candidates)
			if err != nil {
				return err
			}
			readable.IDs = decision.Allowed
		}
	}
	s.out, err = s.r.Read(ctx, c.tx, readable)
	return err
}
