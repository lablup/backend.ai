package replicamachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// move is a Step that moves a replica between two states: the store applies the condition of
// its phase again in the transaction of the move.
type move struct {
	store Store
	t     transition
}

func (s move) Transition() transition { return s.t }

func (s move) step() deployment.ReplicaStep {
	return deployment.ReplicaStep{Phase: s.t.Phase, From: s.t.From, To: s.t.To}
}

func (s move) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.ReplicaCandidates(ctx, s.step(), backoff(b), limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved replica and Stale for any other.
func (s move) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.MoveReplicas(ctx, s.step(), ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved, reconcile.Done), nil
}

// terminateSession asks the session of a terminating replica to end, after the grace period of
// its revision. A replica that never ran has no grace period.
type terminateSession struct{ store Store }

func (terminateSession) Phase() string { return deployment.PhaseTerminateSession }

func (terminateSession) State() deployment.ReplicaState { return deployment.ReplicaTerminating }

func (a terminateSession) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := replicaIDs(skip)
	if err != nil {
		return nil, err
	}
	found, err := a.store.TerminateCandidates(ctx, deployment.Scan[deployment.ReplicaKind]{Backoff: backoff(b), Skip: ids, Limit: limit})
	return runtimeIDs(found), err
}

// Apply returns Done for a replica whose session was asked to end: the session reports its
// end, which the finish of the termination reads. Any other is Stale.
func (a terminateSession) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	asked, err := a.store.TerminateSessions(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, asked, reconcile.Done), nil
}
