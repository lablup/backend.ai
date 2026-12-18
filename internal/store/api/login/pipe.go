package loginstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// body is the statements of one operation, run in the transaction the pipeline opens.
type body[T any] func(ctx context.Context, tx pgx.Tx) (T, error)

// publicRead is the PublicReader of a read before the login: a READ on the primary, so a revoke,
// a block and a password change are seen by the next request.
type publicRead[T any] struct{ run body[T] }

func (publicRead[T]) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: entity.AuthProviderKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_login", CodeOperation: errcode.Read,
	}
}

func (publicRead[T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r publicRead[T]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (T, error) {
	return r.run(ctx, tx)
}

// workerWrite is the WorkerWriter of a write whose proof is in its body: a verified credential,
// a challenge or the session cookie.
type workerWrite[T any] struct{ run body[T] }

func (w workerWrite[T]) Write(ctx context.Context, tx pgx.Tx) (T, error) { return w.run(ctx, tx) }

// read runs run as a pipeline.ReadPublic.
func read[T any](ctx context.Context, s *Store, what string, run body[T]) (T, error) {
	v, err := pipeline.ReadPublic(ctx, s.env, publicRead[T]{run: run})
	if err != nil {
		var zero T
		return zero, fmt.Errorf("login store: %s: %w", what, err)
	}
	return v, nil
}

// write runs run as a pipeline.WriteAsWorker.
func write[T any](ctx context.Context, s *Store, what string, run body[T]) (T, error) {
	v, err := pipeline.WriteAsWorker(ctx, s.env, workerWrite[T]{run: run})
	if err != nil {
		var zero T
		return zero, fmt.Errorf("login store: %s: %w", what, err)
	}
	return v, nil
}
