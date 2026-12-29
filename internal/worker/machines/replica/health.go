package replicamachine

import (
	"context"
	"maps"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// observeHealth reads the health of a running replica with a health check once each poll
// interval and records it. It changes neither the state nor the traffic of the replica.
type observeHealth struct {
	store  Store
	health Health
}

func (observeHealth) Phase() string { return deployment.PhaseObserveHealth }

func (observeHealth) State() deployment.ReplicaState { return deployment.ReplicaRunning }

func (a observeHealth) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := replicaIDs(skip)
	if err != nil {
		return nil, err
	}
	found, err := a.store.HealthCandidates(ctx, deployment.Scan[deployment.ReplicaKind]{Backoff: backoff(b), Skip: ids, Limit: limit})
	return runtimeIDs(found), err
}

// Apply returns Done for every replica it asked for, one with no report included, so each is
// asked again after the poll interval.
func (a observeHealth) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	targets, err := a.store.HealthTargets(ctx, ids)
	if err != nil {
		return nil, err
	}
	reports, err := a.health.ObserveHealth(ctx, slices.Collect(maps.Values(targets)))
	if err != nil {
		return nil, err
	}
	byName := make(map[string]session.KernelHealthReport, len(reports))
	for _, r := range reports {
		byName[r.Name] = r
	}
	found := make(map[deployment.ReplicaID]session.KernelHealthReport, len(reports))
	for id, t := range targets {
		if r, ok := byName[t.Name]; ok {
			found[id] = r
		}
	}
	if err := a.store.RecordHealth(ctx, ids, found); err != nil {
		return nil, err
	}
	return results(rows, ids, reconcile.Done), nil
}
