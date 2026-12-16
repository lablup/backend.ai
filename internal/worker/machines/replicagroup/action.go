package replicagroupmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// step sets the next counts of the rolling deployment of a deploying replica group.
type step struct{ store Store }

func (step) Phase() string { return deployment.PhaseStep }

func (step) State() deployment.GroupState { return deployment.GroupDeploying }

func (a step) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.StepCandidates(ctx, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a group whose counts changed and Stale for any other.
func (a step) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := a.store.StepGroups(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}

// align sets the counts of a ready primary replica group to the replica count of the
// deployment.
type align struct{ store Store }

func (align) Phase() string { return deployment.PhaseAlign }

func (align) State() deployment.GroupState { return deployment.GroupReady }

func (a align) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.AlignCandidates(ctx, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a group whose counts changed and Stale for any other.
func (a align) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := a.store.AlignGroups(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}

// scale makes and ends the replicas of a replica group in one state so the live ones match
// the counts.
type scale struct {
	store Store
	from  deployment.GroupState
}

func (scale) Phase() string { return deployment.PhaseScale }

func (a scale) State() deployment.GroupState { return a.from }

func (a scale) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ScaleCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a group whose replicas changed, Retry for a group whose session
// creation was refused (the store wrote its failure row) and Stale for any other.
func (a scale) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	scaled, err := a.store.ScaleGroups(ctx, a.from, ids)
	if err != nil {
		return nil, err
	}
	out := results(rows, scaled.Changed, reconcile.Applied)
	rejected := make(map[entity.RuntimeID]struct{}, len(scaled.Rejected))
	for _, id := range scaled.Rejected {
		rejected[id.Runtime()] = struct{}{}
	}
	for i, r := range rows {
		if _, ok := rejected[r.ID]; ok {
			out[i] = reconcile.Result{Kind: reconcile.Retry}
		}
	}
	return out, nil
}
