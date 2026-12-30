package workersessionapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/sessionapp/internal/sqlgen"
)

// Store reads and ends the app requests. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker session app store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// Claim makes the next pending request running and returns it, false when there is none. The
// read is in the transaction of the change, so a request that could not be read stays pending.
func (s *Store) Claim(ctx context.Context) (session.AppJob, bool, error) {
	var job session.AppJob
	var found bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, ok, err := db.Optional(s.q.Claim(ctx, tx))
		if err != nil || !ok {
			return err
		}
		job, found, err = s.get(ctx, tx, id)
		return err
	})
	if err != nil {
		return session.AppJob{}, false, fmt.Errorf("claim an app request: %w", err)
	}
	return job, found, nil
}

// Running returns the running requests, the oldest first.
func (s *Store) Running(ctx context.Context) ([]session.AppRequestID, error) {
	ids, err := s.q.Running(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("list the running app requests: %w", err)
	}
	out := make([]session.AppRequestID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewFieldID[session.AppRequestKind](id)
	}
	return out, nil
}

// Get returns the running request id, false when it is not running or was deleted.
func (s *Store) Get(ctx context.Context, id session.AppRequestID) (session.AppJob, bool, error) {
	job, found, err := s.get(ctx, s.pool, id.UUID())
	if err != nil {
		return session.AppJob{}, false, fmt.Errorf("read the app request %s: %w", id, err)
	}
	return job, found, nil
}

// get reads a running request. Arguments or environment variables that do not decode make it
// Unreadable: the error of the decoder may hold a value.
func (s *Store) get(ctx context.Context, q sqlgen.DBTX, id uuid.UUID) (session.AppJob, bool, error) {
	r, ok, err := db.Optional(s.q.Get(ctx, q, id))
	if err != nil || !ok {
		return session.AppJob{}, false, err
	}
	job := session.AppJob{
		ID: entity.NewFieldID[session.AppRequestKind](r.ID), SessionID: r.SessionID, KernelID: r.KernelID,
		EnvironmentID: r.ExecutionEnvironmentID, AppName: r.AppName, Operation: session.AppOperation(r.Operation),
		Replaced: !r.IsCurrent, SessionState: session.State(r.SessionState), KernelState: session.State(r.KernelState),
		Running: time.Duration(r.RunningSeconds * float64(time.Second)),
	}
	job.Unreadable = json.Unmarshal(r.Arguments, &job.Arguments) != nil || json.Unmarshal(r.Environ, &job.Environ) != nil
	return job, true, nil
}

// Finish ends the running request id as status, with reason when it failed. A request that is
// not running stays as it is.
func (s *Store) Finish(ctx context.Context, id session.AppRequestID, status session.AppRequestStatus, reason string) error {
	err := s.q.Finish(ctx, s.pool, sqlgen.FinishParams{
		ID: id.UUID(), Status: string(status), ErrorMessage: pgtype.Text{String: reason, Valid: reason != ""},
	})
	if err != nil {
		return fmt.Errorf("end the app request %s: %w", id, err)
	}
	return nil
}
