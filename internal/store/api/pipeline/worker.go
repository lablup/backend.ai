package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// WorkerWriter is a write of a caller that has no acting user and whose proof of identity is
// something other than a login, such as the secret of a webhook. Its body is the whole check:
// it verifies the proof before it writes.
type WorkerWriter[T any] interface {
	// Write runs in a read-write transaction with the worker as the actor. An error rolls the
	// transaction back.
	Write(ctx context.Context, tx pgx.Tx) (T, error)
}

// WriteAsWorker runs one write as the worker in one READ COMMITTED transaction on the primary:
// the actor of the context is the worker, so the history rows of the body name it. It needs no
// acting user, makes no gate decision and records no audit entry and no write position. Use it
// only for a request that proves itself in the body.
func WriteAsWorker[T any](ctx context.Context, env Env, w WorkerWriter[T]) (T, error) {
	body := &workerBody[T]{w: w}
	c := &call{env: env}
	steps := chain{writeTx{}, body}
	if err := steps.run(requestctx.WithActor(ctx, requestctx.WorkerActor()), c); err != nil {
		var zero T
		return zero, err
	}
	return body.value, nil
}

// workerBody runs the body of a WorkerWriter.
type workerBody[T any] struct {
	w     WorkerWriter[T]
	value T
}

func (s *workerBody[T]) around(ctx context.Context, c *call, next chain) error {
	v, err := s.w.Write(ctx, c.tx)
	if err != nil {
		return err
	}
	s.value = v
	return next.run(ctx, c)
}
