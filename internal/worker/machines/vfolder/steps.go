package vfoldermachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

type transition = worker.Transition[lifecycle.State, lifecycle.DesiredState]

// finishCreate moves a creating vfolder whose folder operation succeeded to ready.
type finishCreate struct {
	store Store
	t     transition
}

func (s finishCreate) Transition() transition { return s.t }

func (s finishCreate) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FinishCreateCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved vfolder and Stale for any other.
func (s finishCreate) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.FinishCreate(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

// failCreate moves a creating vfolder whose folder operation failed to failed, with the reason
// of the report in the history.
type failCreate struct {
	store Store
	t     transition
}

func (s failCreate) Transition() transition { return s.t }

func (s failCreate) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FailCreateCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved vfolder and Stale for any other.
func (s failCreate) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.FailCreate(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

// beginPurge moves a vfolder whose purge is requested to purging.
type beginPurge struct {
	store Store
	t     transition
}

func (s beginPurge) Transition() transition { return s.t }

func (s beginPurge) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.BeginPurgeCandidates(ctx, s.t.From, vfolder.Backoff{Base: b.Base, Max: b.Max}, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved vfolder and Stale for any other.
func (s beginPurge) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.BeginPurge(ctx, s.t.From, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

// purge deletes a purging vfolder whose folder is deleted.
type purge struct {
	store Store
	t     transition
}

func (s purge) Transition() transition { return s.t }

func (s purge) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.PurgeCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a deleted vfolder, Wait for one that waits for a kernel, a clone or its
// folder, Retry for one a model card names and Stale for any other.
func (s purge) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	res, err := s.store.Purge(ctx, ids)
	if err != nil {
		return nil, err
	}
	purged, waiting, named := idSet(res.Purged), idSet(res.Waiting), idSet(res.WithModelCard)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		switch {
		case has(purged, r.ID):
			kind = reconcile.Done
		case has(waiting, r.ID):
			kind = reconcile.Wait
		case has(named, r.ID):
			kind = reconcile.Retry
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

func has(set map[entity.RuntimeID]struct{}, id entity.RuntimeID) bool {
	_, ok := set[id]
	return ok
}
