package replicamachine

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state of one replica. A replica has no request, so its Desired is empty.
type Row = deployment.ReplicaRow

// Store is the store of the replica Machine (`store/worker/deployment`).
type Store interface {
	CurrentReplicas(ctx context.Context, ids []deployment.ReplicaID) ([]Row, error)
	ReplicaCandidates(ctx context.Context, step deployment.ReplicaStep, b deployment.Backoff, limit int) ([]deployment.ReplicaID, error)
	MoveReplicas(ctx context.Context, step deployment.ReplicaStep, ids []deployment.ReplicaID) ([]deployment.ReplicaID, error)

	TerminateCandidates(ctx context.Context, in deployment.Scan[deployment.ReplicaKind]) ([]deployment.ReplicaID, error)
	TerminateSessions(ctx context.Context, ids []deployment.ReplicaID) ([]deployment.ReplicaID, error)

	LabelCandidates(ctx context.Context, state deployment.ReplicaState, in deployment.Scan[deployment.ReplicaKind]) ([]deployment.ReplicaID, error)
	LabelTargets(ctx context.Context, state deployment.ReplicaState, ids []deployment.ReplicaID) ([]deployment.TrafficLabel, error)
	RecordLabels(ctx context.Context, state deployment.ReplicaState, written []deployment.TrafficLabel, failed []deployment.TrafficLabelFailure) ([]deployment.ReplicaID, error)

	HealthCandidates(ctx context.Context, in deployment.Scan[deployment.ReplicaKind]) ([]deployment.ReplicaID, error)
	HealthTargets(ctx context.Context, ids []deployment.ReplicaID) (map[deployment.ReplicaID]session.KernelTarget, error)
	RecordHealth(ctx context.Context, ids []deployment.ReplicaID, reports map[deployment.ReplicaID]session.KernelHealthReport) error
}

// Health reads the health of the kernels of replicas (`worker/environment`). A kernel with no
// report is not unhealthy: its health is not known.
type Health interface {
	ObserveHealth(ctx context.Context, targets []session.KernelTarget) ([]session.KernelHealthReport, error)
}

// Labels writes the traffic label of the Pod of a replica (`worker/environment`).
type Labels interface {
	LabelReplica(ctx context.Context, env *entity.ExecutionEnvironmentID, replica appaddress.Replica) (appaddress.Reply, error)
}

type transition = worker.Transition[deployment.ReplicaState, lifecycle.DesiredState]

// Machine is the Machine of the replica. Build it with New.
type Machine struct {
	store   Store
	steps   []reconcile.Step[deployment.ReplicaState, lifecycle.DesiredState]
	actions []reconcile.Action[deployment.ReplicaState, lifecycle.DesiredState]
}

// transitions returns the transitions of the replica, in priority order within each state.
// The force of a deployment ends its replicas in the transaction of the deployment, so a
// replica has no step for it.
func transitions() []transition {
	t := func(phase string, from, to deployment.ReplicaState) transition {
		return transition{Phase: phase, From: from, Desired: lifecycle.NoRequest, To: to}
	}
	return []transition{
		t(deployment.PhaseBeginRunning, deployment.ReplicaCreating, deployment.ReplicaRunning),
		t(deployment.PhaseFailCreating, deployment.ReplicaCreating, deployment.ReplicaTerminated),
		t(deployment.PhaseBeginTerminating, deployment.ReplicaCreating, deployment.ReplicaTerminating),

		t(deployment.PhaseBeginTerminating, deployment.ReplicaRunning, deployment.ReplicaTerminating),

		t(deployment.PhaseFinishTerminating, deployment.ReplicaTerminating, deployment.ReplicaTerminated),
	}
}

// New returns the Machine on store. health and labels are nil in a worker with no execution
// environment: the health of the replicas is not observed, a running replica gets no label, and
// a terminating one is recorded as not receiving, since there is no Pod.
func New(store Store, health Health, labels Labels) (*Machine, error) {
	if store == nil {
		return nil, errors.New("replica machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range transitions() {
		m.steps = append(m.steps, move{store: store, t: t})
	}
	m.actions = []reconcile.Action[deployment.ReplicaState, lifecycle.DesiredState]{terminateSession{store: store}}
	if health != nil {
		m.actions = append(m.actions, observeHealth{store: store, health: health})
	}
	m.actions = append(m.actions, labelTraffic{store: store, labels: labels, state: deployment.ReplicaTerminating})
	if labels != nil {
		m.actions = append(m.actions, labelTraffic{store: store, labels: labels, state: deployment.ReplicaRunning})
	}
	return m, nil
}

// Type returns the replica.
func (m *Machine) Type() entity.Type { return deployment.ReplicaKind{}.Type() }

// Current reads the rows of the replicas of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := replicaIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.CurrentReplicas(ctx, list)
}

// Steps returns the transitions of the replica.
func (m *Machine) Steps() []reconcile.Step[deployment.ReplicaState, lifecycle.DesiredState] {
	return m.steps
}

// Actions returns the Actions of the replica.
func (m *Machine) Actions() []reconcile.Action[deployment.ReplicaState, lifecycle.DesiredState] {
	return m.actions
}

func replicaIDs(ids []entity.RuntimeID) ([]deployment.ReplicaID, error) {
	out := make([]deployment.ReplicaID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[deployment.ReplicaKind](r)
		if err != nil {
			return nil, fmt.Errorf("replica machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]deployment.ReplicaID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return replicaIDs(ids)
}

func runtimeIDs(ids []deployment.ReplicaID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func backoff(b reconcile.Backoff) deployment.Backoff {
	return deployment.Backoff{Base: b.Base, Max: b.Max}
}

// results gives each row of rows the kind for the id it has in done, and Stale otherwise.
func results(rows []Row, done []deployment.ReplicaID, kind reconcile.ResultKind) []reconcile.Result {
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
