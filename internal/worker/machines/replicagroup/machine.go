package replicagroupmachine

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state of one replica group. A replica group has no request, so its Desired is
// empty.
type Row = deployment.GroupRow

type groupKind = deployment.ReplicaGroupKind

// Store is the store of the replica group Machine (`store/worker/deployment`).
type Store interface {
	CurrentGroups(ctx context.Context, ids []deployment.ReplicaGroupID) ([]Row, error)
	GroupCandidates(ctx context.Context, step deployment.GroupStep, b deployment.Backoff, limit int) ([]deployment.ReplicaGroupID, error)
	MoveGroups(ctx context.Context, step deployment.GroupStep, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error)

	StepCandidates(ctx context.Context, in deployment.Scan[groupKind]) ([]deployment.ReplicaGroupID, error)
	StepGroups(ctx context.Context, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error)
	AlignCandidates(ctx context.Context, in deployment.Scan[groupKind]) ([]deployment.ReplicaGroupID, error)
	AlignGroups(ctx context.Context, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error)
	ScaleCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[groupKind]) ([]deployment.ReplicaGroupID, error)
	ScaleGroups(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID) (deployment.Scaled, error)
}

type transition = worker.Transition[deployment.GroupState, lifecycle.DesiredState]

// Machine is the Machine of the replica group. Build it with New.
type Machine struct {
	store   Store
	steps   []reconcile.Step[deployment.GroupState, lifecycle.DesiredState]
	actions []reconcile.Action[deployment.GroupState, lifecycle.DesiredState]
}

// transitions returns the transitions of the replica group, in priority order within each
// state. The force of a deployment ends its groups in the transaction of the deployment, so a
// group has no step for it.
func transitions() []transition {
	t := func(phase string, from, to deployment.GroupState) transition {
		return transition{Phase: phase, From: from, Desired: lifecycle.NoRequest, To: to}
	}
	return []transition{
		t(deployment.PhaseBeginTerminating, deployment.GroupReady, deployment.GroupTerminating),
		t(deployment.PhaseBeginDeploying, deployment.GroupReady, deployment.GroupDeploying),

		t(deployment.PhaseBeginTerminating, deployment.GroupDeploying, deployment.GroupTerminating),
		t(deployment.PhaseFinishRollingBack, deployment.GroupDeploying, deployment.GroupReady),
		t(deployment.PhaseFinishDeploying, deployment.GroupDeploying, deployment.GroupReady),

		t(deployment.PhaseFinishTerminating, deployment.GroupTerminating, deployment.GroupTerminated),
	}
}

// New returns the Machine on store.
func New(store Store) (*Machine, error) {
	if store == nil {
		return nil, errors.New("replica group machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range transitions() {
		m.steps = append(m.steps, move{store: store, t: t})
	}
	m.actions = []reconcile.Action[deployment.GroupState, lifecycle.DesiredState]{
		step{store: store},
		align{store: store},
		scale{store: store, from: deployment.GroupDeploying},
		scale{store: store, from: deployment.GroupReady},
	}
	return m, nil
}

// Type returns the replica group.
func (m *Machine) Type() entity.Type { return deployment.ReplicaGroupKind{}.Type() }

// Current reads the rows of the replica groups of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := groupIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.CurrentGroups(ctx, list)
}

// Steps returns the transitions of the replica group.
func (m *Machine) Steps() []reconcile.Step[deployment.GroupState, lifecycle.DesiredState] {
	return m.steps
}

// Actions returns the Actions of the replica group.
func (m *Machine) Actions() []reconcile.Action[deployment.GroupState, lifecycle.DesiredState] {
	return m.actions
}

func groupIDs(ids []entity.RuntimeID) ([]deployment.ReplicaGroupID, error) {
	out := make([]deployment.ReplicaGroupID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[groupKind](r)
		if err != nil {
			return nil, fmt.Errorf("replica group machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]deployment.ReplicaGroupID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return groupIDs(ids)
}

func runtimeIDs(ids []deployment.ReplicaGroupID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func backoff(b reconcile.Backoff) deployment.Backoff {
	return deployment.Backoff{Base: b.Base, Max: b.Max}
}

func scan(b reconcile.Backoff, skip []entity.RuntimeID, limit int) (deployment.Scan[groupKind], error) {
	ids, err := groupIDs(skip)
	if err != nil {
		return deployment.Scan[groupKind]{}, err
	}
	return deployment.Scan[groupKind]{Backoff: backoff(b), Skip: ids, Limit: limit}, nil
}

// results gives each row of rows the kind for the id it has in done, and Stale otherwise.
func results(rows []Row, done []deployment.ReplicaGroupID, kind reconcile.ResultKind) []reconcile.Result {
	set := make(map[entity.RuntimeID]struct{}, len(done))
	for _, id := range done {
		set[id.Runtime()] = struct{}{}
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		k := reconcile.Stale
		if _, ok := set[r.ID]; ok {
			k = kind
		}
		out = append(out, reconcile.Result{Kind: k})
	}
	return out
}
