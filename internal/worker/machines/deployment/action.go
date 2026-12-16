package deploymentmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// prepare gives the target revision of a deploying deployment the replica group it needs.
type prepare struct{ store Store }

func (prepare) Phase() string { return deployment.PhasePrepareTarget }

func (prepare) State() deployment.State { return deployment.StateDeploying }

func (a prepare) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.PrepareCandidates(ctx, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a deployment whose group changed and Stale for any other.
func (a prepare) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := a.store.PrepareTargets(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}

// shift moves the traffic of a deploying deployment to its target replica group.
type shift struct{ store Store }

func (shift) Phase() string { return deployment.PhaseShiftTraffic }

func (shift) State() deployment.State { return deployment.StateDeploying }

func (a shift) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.TrafficCandidates(ctx, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a deployment whose weights changed, Wait for one the strategy has
// nothing to move for yet, and Stale for any other.
func (a shift) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	shifted, err := a.store.ShiftTraffic(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := results(rows, shifted.Moved, reconcile.Applied)
	waiting := make(map[entity.RuntimeID]struct{}, len(shifted.Waiting))
	for _, id := range shifted.Waiting {
		waiting[id.Runtime()] = struct{}{}
	}
	for i, r := range rows {
		if _, ok := waiting[r.ID]; ok {
			out[i] = reconcile.Result{Kind: reconcile.Wait}
		}
	}
	return out, nil
}

// rollback gives the traffic of a rolling back deployment to its primary replica group.
type rollback struct{ store Store }

func (rollback) Phase() string { return deployment.PhaseRollbackTraffic }

func (rollback) State() deployment.State { return deployment.StateRollingBack }

func (a rollback) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.RollbackCandidates(ctx, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a deployment whose traffic moved back and Stale for any other.
func (a rollback) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := a.store.RollbackTraffic(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}

// autoScale sets the replica count of a deployment from its rules in one state.
type autoScale struct {
	store Store
	from  deployment.State
}

func (autoScale) Phase() string { return deployment.PhaseAutoScale }

func (a autoScale) State() deployment.State { return a.from }

func (a autoScale) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.AutoScaleCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a deployment whose count changed, Retry for one whose metric could
// not be read (its failure row is written) and Done for any other: the rules were read and none
// changed it, which wakes nothing and is not asked again within the poll.
func (a autoScale) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	scaled, err := a.store.AutoScale(ctx, a.from, ids)
	if err != nil {
		return nil, err
	}
	changed := make(map[entity.RuntimeID]struct{}, len(scaled.Changed))
	for _, id := range scaled.Changed {
		changed[id.Runtime()] = struct{}{}
	}
	failed := make(map[entity.RuntimeID]struct{}, len(scaled.Failed))
	for _, id := range scaled.Failed {
		failed[id.Runtime()] = struct{}{}
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Done
		if _, ok := changed[r.ID]; ok {
			kind = reconcile.Applied
		} else if _, ok := failed[r.ID]; ok {
			kind = reconcile.Retry
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// putRoute registers the route of a deployment in one state.
type putRoute struct {
	store Store
	from  deployment.State
}

func (putRoute) Phase() string { return deployment.PhasePutRoute }

func (a putRoute) State() deployment.State { return a.from }

func (a putRoute) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.RouteCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Done for a deployment whose route was put and Stale for any other.
func (a putRoute) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	put, err := a.store.PutRoutes(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, put, reconcile.Done), nil
}

// removeRoute removes the route of a terminating deployment.
type removeRoute struct{ store Store }

func (removeRoute) Phase() string { return deployment.PhaseDeleteRoute }

func (removeRoute) State() deployment.State { return deployment.StateTerminating }

func (a removeRoute) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.RouteRemovalCandidates(ctx, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a deployment whose route is removed, which the finish of the
// termination reads, and Stale for any other.
func (a removeRoute) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	removed, err := a.store.RemoveRoutes(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, removed, reconcile.Applied), nil
}
