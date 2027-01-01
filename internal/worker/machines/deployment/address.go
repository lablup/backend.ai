package deploymentmachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// writeAddress writes the pending ingress frontends of the deployments of one state.
type writeAddress struct {
	store  Store
	writer appaddress.Writer
	from   deployment.State
}

func (writeAddress) Phase() string { return deployment.PhaseWriteAddress }

func (a writeAddress) State() deployment.State { return a.from }

func (a writeAddress) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.AddressCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Retry for a deployment whose cluster could not be asked (its failure row is
// written), Stale for one with no pending frontend and Wait for any other, one the cluster has
// not answered for too: Wait does not keep the deployment out of Candidates for the poll
// interval, so a later change is written at the next wake-up. A write of the same values again
// only reads the cluster. An environment whose request timed out is not asked again for the
// rest of the rows, so it delays the others by one timeout. A written address the cluster has not
// answered for is read again within the Apply, so that it is recorded applied without waiting for
// the recheck time of the store and a later poll; an environment that did not answer in that time
// delays the others by it once.
//
// The result is Wait though the addresses are recorded: the loop leaves the target of an Action
// that returned Done or Applied out for the poll interval, and a pended frontend of it would wait.
func (a writeAddress) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	batch := a.writer.NewBatch()
	out := make([]reconcile.Result, 0, len(rows))
	for _, id := range ids {
		kind, err := a.deployment(ctx, id, batch)
		if err != nil {
			return nil, err
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// deployment writes and records the pending frontends of one deployment.
func (a writeAddress) deployment(ctx context.Context, id entity.DeploymentID, batch appaddress.Batch) (reconcile.ResultKind, error) {
	frontends, err := a.store.PendingFrontends(ctx, id)
	if err != nil {
		return "", err
	}
	writes := make([]appaddress.Write, 0, len(frontends))
	unreached, deferred := false, false
	for _, frontend := range frontends {
		target, ok, err := a.store.AddressTarget(ctx, frontend)
		if err != nil {
			return "", err
		}
		if !ok {
			continue
		}
		w := batch.Write(ctx, target.Plan())
		if w.Deferred {
			deferred = true
			continue
		}
		unreached = unreached || w.Unreached
		writes = append(writes, w)
	}
	if len(writes) == 0 {
		// A deferred write is tried again at the next wake-up or poll, with no failure row.
		if deferred {
			return reconcile.Wait, nil
		}
		return reconcile.Stale, nil
	}
	if err := a.store.RecordAddresses(ctx, a.from, id, writes); err != nil {
		return "", err
	}
	if unreached {
		return reconcile.Retry, nil
	}
	return reconcile.Wait, nil
}
