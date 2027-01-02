package replicagroupmachine

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// ReplaceStore is the store of the replace_sessions Action (`store/worker/deployment`).
type ReplaceStore interface {
	ReplaceSessionCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[groupKind]) ([]deployment.ReplicaGroupID, error)
	ReplaceSessions(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error)
}

// RunReplacements adds the replace_sessions Actions: the sessions of a deploying or ready group
// its environment accepted end as the replicas of the environment get ready.
func (m *Machine) RunReplacements(store ReplaceStore) error {
	if store == nil {
		return errors.New("replica group machine: the replace store is required")
	}
	for _, from := range []deployment.GroupState{deployment.GroupDeploying, deployment.GroupReady} {
		m.actions = append(m.actions, replace{store: store, from: from})
	}
	return nil
}

// replace ends the replicas of sessions of a replica group that its environment replaces.
type replace struct {
	store ReplaceStore
	from  deployment.GroupState
}

func (replace) Phase() string { return deployment.PhaseReplaceSessions }

func (a replace) State() deployment.GroupState { return a.from }

func (a replace) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	in, err := scan(b, skip, limit)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ReplaceSessionCandidates(ctx, a.from, in)
	return runtimeIDs(ids), err
}

// Apply returns Applied for a group whose replicas ended and Stale for any other.
func (a replace) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	done, err := a.store.ReplaceSessions(ctx, a.from, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Applied), nil
}
