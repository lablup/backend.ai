package replicagroupmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// move is a Step that moves a replica group between two states: the store applies the
// condition of its phase again in the transaction of the move.
type move struct {
	store Store
	t     transition
}

func (s move) Transition() transition { return s.t }

func (s move) step() deployment.GroupStep {
	return deployment.GroupStep{Phase: s.t.Phase, From: s.t.From, To: s.t.To}
}

func (s move) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.GroupCandidates(ctx, s.step(), backoff(b), limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved replica group and Stale for any other.
func (s move) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.MoveGroups(ctx, s.step(), ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved, reconcile.Done), nil
}
