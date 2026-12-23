package deploymentgroupmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// action is what the Actions share.
type action struct {
	store Store
	phase string
	from  state
}

func (a action) Phase() string { return a.phase }

func (a action) State() state { return a.from }

func (a action) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := groupIDs(skip)
	if err != nil {
		return nil, err
	}
	q := deployment.GroupQuery{Phase: a.phase, From: a.from, Scan: deployment.Scan[deploymentgroup.Kind]{Skip: ids, Limit: limit}}
	return candidates(ctx, a.store, q, b)
}

// apply runs op on the groups of rows: Applied for a changed group and Stale for any other.
func apply(ctx context.Context, rows []worker.Row[state, desired], op func(context.Context, []groupID) ([]groupID, error)) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := op(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}

// create makes the deployments of the components whose dependencies are ready.
type create struct{ action }

// Apply returns Retry for a group of which a component was not made (its failure row is
// written), Applied for one that got a component and Stale for any other.
func (a create) Apply(ctx context.Context, rows []worker.Row[state, desired]) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	created, err := a.store.CreateComponents(ctx, a.from, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, created.Done, reconcile.Applied, created.Failed...), nil
}

// markReady records the components that became ready.
type markReady struct{ action }

func (a markReady) Apply(ctx context.Context, rows []worker.Row[state, desired]) ([]reconcile.Result, error) {
	return apply(ctx, rows, func(ctx context.Context, ids []groupID) ([]groupID, error) {
		return a.store.MarkReady(ctx, a.from, ids)
	})
}

// failComponents marks failed the components of a ready group that are late.
type failComponents struct{ action }

func (a failComponents) Apply(ctx context.Context, rows []worker.Row[state, desired]) ([]reconcile.Result, error) {
	return apply(ctx, rows, a.store.FailComponents)
}

// end ends the deployments of components and deletes the removed ones.
type end struct{ action }

func (a end) Apply(ctx context.Context, rows []worker.Row[state, desired]) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := a.store.EndComponents(ctx, a.from, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}
