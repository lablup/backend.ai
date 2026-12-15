package imagemachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const purgePhase = "purge"

// purge deletes a purging image.
type purge struct {
	store Store
	t     worker.Transition[lifecycle.State, lifecycle.DesiredState]
}

func (s purge) Transition() worker.Transition[lifecycle.State, lifecycle.DesiredState] {
	return s.t
}

func (s purge) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.PurgeCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for an image in `purging` whose row it deleted and Stale for any other.
func (s purge) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	res, err := s.store.Purge(ctx, ids)
	if err != nil {
		return nil, err
	}
	purged := idSet(res.Purged)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := purged[r.ID]; ok {
			kind = reconcile.Done
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}
