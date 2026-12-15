package projectmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const beginPurgePhase = "begin_purge"

// beginPurge moves a deleted project whose purge is requested to purging.
type beginPurge struct {
	store Store
	t     worker.Transition[lifecycle.State, lifecycle.DesiredState]
}

func (s beginPurge) Transition() worker.Transition[lifecycle.State, lifecycle.DesiredState] {
	return s.t
}

func (s beginPurge) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.BeginPurgeCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved project and Stale for any other.
func (s beginPurge) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.BeginPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

// beginPurgeOwned moves a ready project whose purge is requested to purging.
type beginPurgeOwned struct {
	store Store
	t     worker.Transition[lifecycle.State, lifecycle.DesiredState]
}

func (s beginPurgeOwned) Transition() worker.Transition[lifecycle.State, lifecycle.DesiredState] {
	return s.t
}

func (s beginPurgeOwned) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.BeginPurgeOwnedCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved project and Stale for any other.
func (s beginPurgeOwned) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.BeginPurgeOwned(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}
