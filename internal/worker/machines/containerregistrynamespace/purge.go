package containerregistrynamespacemachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const purgePhase = "purge"

// purge deletes a purging container registry namespace that an image does not name.
type purge struct {
	store Store
	t     worker.Transition[lifecycle.State, lifecycle.DesiredState]
}

func (s purge) Transition() worker.Transition[lifecycle.State, lifecycle.DesiredState] {
	return s.t
}

// Candidates leaves out the container registry namespaces with children, which would return Wait.
func (s purge) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.PurgeCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a deleted container registry namespace, Wait for a container registry namespace with children and Stale for
// any other.
func (s purge) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	res, err := s.store.Purge(ctx, ids)
	if err != nil {
		return nil, err
	}
	purged, waiting := idSet(res.Purged), idSet(res.WithChildren)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := purged[r.ID]; ok {
			kind = reconcile.Done
		} else if _, ok := waiting[r.ID]; ok {
			kind = reconcile.Wait
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}
