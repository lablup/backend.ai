package deploymentgroupmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// move is a Step that moves a group between two states: the store applies the condition of its
// phase again in the transaction of the move.
type move struct {
	store Store
	t     worker.Transition[state, desired]
}

func (s move) Transition() worker.Transition[state, desired] { return s.t }

func (s move) query() deployment.GroupQuery {
	return deployment.GroupQuery{Phase: s.t.Phase, From: s.t.From}
}

func (s move) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	q := s.query()
	q.Scan.Limit = limit
	return candidates(ctx, s.store, q, b)
}

// Apply returns Done for a moved group and Stale for any other.
func (s move) Apply(ctx context.Context, rows []worker.Row[state, desired]) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.MoveGroups(ctx, s.query(), s.t.To, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved, reconcile.Done), nil
}
