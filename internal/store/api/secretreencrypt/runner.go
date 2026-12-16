package secretreencryptstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
)

// Runner is the pass for the admin command, which runs outside the server with no acting user.
// It asks no gate and records no audit entry: the operator holds the database and the keys.
// Each statement is atomic on its own, and a row that changed after the read is left as it is,
// so the pass is safe to run next to a running server.
type Runner struct {
	pool *pgxpool.Pool
	e    *engine
}

// NewRunner returns the Runner over pool, which holds the primary.
func NewRunner(pool *pgxpool.Pool, secrets *secret.Pool) (*Runner, error) {
	if pool == nil {
		return nil, errors.New("secret runner: the pool is required")
	}
	if secrets == nil {
		return nil, errors.New("secret runner: Secrets is required")
	}
	e, err := newEngine(secrets)
	if err != nil {
		return nil, err
	}
	return &Runner{pool: pool, e: e}, nil
}

// Status counts the stored secrets of every column per provider and key id.
func (r *Runner) Status(ctx context.Context) (secretreencrypt.Status, error) {
	return r.e.status(ctx, r.pool)
}

// Reencrypt is Store.Reencrypt without the gate.
func (r *Runner) Reencrypt(ctx context.Context) (secretreencrypt.Result, error) {
	var res secretreencrypt.Result
	for _, t := range r.e.targets {
		after := uuid.Nil
		for {
			c, err := r.e.reencryptChunk(ctx, r.pool, t, after)
			if err != nil {
				return secretreencrypt.Result{}, err
			}
			res.Scanned += c.scanned
			res.Reencrypted += c.reencrypted
			if c.done() {
				break
			}
			after = c.last
		}
	}
	st, err := r.Status(ctx)
	if err != nil {
		return secretreencrypt.Result{}, err
	}
	res.Status = st
	return res, nil
}
