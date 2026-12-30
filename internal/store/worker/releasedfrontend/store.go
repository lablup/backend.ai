package workerreleasedfrontend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressrules "github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend/internal/sqlgen"
)

// Store reads and removes the releasing ingress frontends. Build it with New.
type Store struct {
	wake  Waker
	pool  *pgxpool.Pool
	q     *sqlgen.Queries
	claim *ingressclaim.Writer
}

// Waker marks the Machine of a type; *wakeup.Notifier implements it.
type Waker interface {
	Notify(t entity.Type)
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool, wake Waker) (*Store, error) {
	if pool == nil || wake == nil {
		return nil, errors.New("worker released frontend store: pool and wake are required")
	}
	claim, err := ingressclaim.New(ingressrules.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{wake: wake, pool: pool, q: sqlgen.New(), claim: claim}, nil
}

// Due returns at most limit frontends that are releasing for grace or longer.
func (s *Store) Due(ctx context.Context, grace time.Duration, limit int) ([]ingressrules.Released, error) {
	rows, err := s.q.ListReleasedFrontends(ctx, s.pool, sqlgen.ListReleasedFrontendsParams{
		Grace: pgtype.Interval{Microseconds: grace.Microseconds(), Valid: true}, Lim: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the releasing frontends: %w", err)
	}
	out := make([]ingressrules.Released, len(rows))
	for i, r := range rows {
		out[i] = ingressrules.Released{
			Frontend: r.ID, EnvironmentID: r.ExecutionEnvironmentID,
		}
	}
	return out, nil
}

// Remove deletes the releasing frontend, whose routes are deleted, and wakes the deployment
// Machine when the addresses of other frontends have to be written again.
func (s *Store) Remove(ctx context.Context, id ingressfrontend.FrontendID) error {
	pended := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		pended, err = s.claim.RemoveReleased(ctx, tx, id.UUID(), targets{})
		return err
	})
	if err != nil {
		return fmt.Errorf("remove the ingress frontend %s: %w", id, err)
	}
	if pended {
		s.wake.Notify(entity.DeploymentKind{}.Type())
	}
	return nil
}

// targets judges the end of a session or a deployment by the rules of the domain.
type targets struct{}

func (targets) Ended(target entity.Type, state string) bool {
	switch target {
	case entity.SessionKind{}.Type():
		return session.State(state).Finished()
	case entity.DeploymentKind{}.Type():
		return deployment.State(state) == deployment.StateTerminated
	}
	return false
}

// Defer puts the releasing frontend behind the others.
func (s *Store) Defer(ctx context.Context, id ingressfrontend.FrontendID) error {
	if err := s.q.DeferReleasedFrontend(ctx, s.pool, id); err != nil {
		return fmt.Errorf("defer the ingress frontend %s: %w", id, err)
	}
	return nil
}
