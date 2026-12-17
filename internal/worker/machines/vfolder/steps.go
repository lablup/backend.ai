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
	paths pathRequirer
}

func (s finishCreate) Transition() transition { return s.t }

func (s finishCreate) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FinishCreateCandidates(ctx, b.Base, b.Max, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved vfolder and Stale for any other. A vfolder on a volume that a
// Storage Proxy serves is not moved while it has no relative path: it is Retry, with a failure
// row.
func (s finishCreate) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	pathless, err := s.pathless(ctx, ids)
	if err != nil {
		return nil, err
	}
	var ready []entity.VFolderID
	for _, id := range ids {
		if _, no := pathless[id]; !no {
			ready = append(ready, id)
		}
	}
	moved, err := s.store.FinishCreate(ctx, ready)
	if err != nil {
		return nil, err
	}
	if len(pathless) > 0 {
		failures := make([]vfolder.Failure, 0, len(pathless))
		for _, id := range ids {
			if _, no := pathless[id]; no {
				failures = append(failures, vfolder.Failure{ID: id, Code: vfolder.CodePathMissing, Message: "the folder operation succeeded but the vfolder has no relative path"})
			}
		}
		if err := s.store.RecordFailures(ctx, vfolder.StateCreating, vfolder.PhaseFinishCreate, failures); err != nil {
			return nil, err
		}
	}
	out := results(rows, moved)
	for i, r := range rows {
		id, err := entity.As[entity.VFolderKind](r.ID)
		if err != nil {
			return nil, err
		}
		if _, no := pathless[id]; no {
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		}
	}
	return out, nil
}

// pathless returns the vfolders of ids on a volume a Storage Proxy serves that have no relative
// path.
func (s finishCreate) pathless(ctx context.Context, ids []entity.VFolderID) (map[entity.VFolderID]struct{}, error) {
	if s.paths == nil {
		return nil, nil
	}
	works, err := s.store.Load(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[entity.VFolderID]struct{}{}
	for _, w := range works {
		if w.Folder.RelativePath == "" && s.paths.Serves(w.Folder.VolumeName) {
			out[w.ID] = struct{}{}
		}
	}
	return out, nil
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
