package deploymentmachine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the request of one deployment.
type Row = deployment.Row

// Store is the store of the deployment Machine (`store/worker/deployment`).
type Store interface {
	CurrentDeployments(ctx context.Context, ids []entity.DeploymentID) ([]Row, error)
	DeploymentCandidates(ctx context.Context, step deployment.Step, b deployment.Backoff, limit int) ([]entity.DeploymentID, error)
	MoveDeployments(ctx context.Context, step deployment.Step, ids []entity.DeploymentID) ([]entity.DeploymentID, error)

	PrepareCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error)
	PrepareTargets(ctx context.Context, ids []entity.DeploymentID) ([]entity.DeploymentID, error)
	TrafficCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error)
	ShiftTraffic(ctx context.Context, ids []entity.DeploymentID) (deployment.Shifted, error)
	RollbackCandidates(ctx context.Context, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error)
	RollbackTraffic(ctx context.Context, ids []entity.DeploymentID) ([]entity.DeploymentID, error)

	AddressCandidates(ctx context.Context, state deployment.State, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error)
	PendingFrontends(ctx context.Context, id entity.DeploymentID) ([]ingressfrontend.FrontendID, error)
	AddressTarget(ctx context.Context, id ingressfrontend.FrontendID) (appaddress.Target, bool, error)
	RecordAddresses(ctx context.Context, state deployment.State, id entity.DeploymentID, writes []appaddress.Write) error

	// HasMetrics tells whether the auto scaling Action has the source it calls; the Machine has
	// the Action only when it does.
	HasMetrics() bool
	AutoScaleCandidates(ctx context.Context, from deployment.State, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error)
	AutoScale(ctx context.Context, from deployment.State, ids []entity.DeploymentID) (deployment.AutoScaled, error)
}

// Machine is the Machine of the deployment. Build it with New.
type Machine struct {
	store   Store
	steps   []reconcile.Step[deployment.State, deployment.DesiredState]
	actions []reconcile.Action[deployment.State, deployment.DesiredState]
}

// transition is one row of the transition table of the deployment, in priority order within
// its (From, Desired).
type transition = worker.Transition[deployment.State, deployment.DesiredState]

// transitions returns the transitions of the deployment. In each (From, Desired) the force
// comes first and the conditions of the others do not overlap.
func transitions() []transition {
	t := func(phase string, from deployment.State, desired deployment.DesiredState, to deployment.State) transition {
		return transition{Phase: phase, From: from, Desired: desired, To: to}
	}
	const (
		ready      = deployment.DesiredReady
		terminated = deployment.DesiredTerminated
	)
	return []transition{
		t(deployment.PhaseBeginDeploying, deployment.StatePending, ready, deployment.StateDeploying),
		t(deployment.PhaseForce, deployment.StatePending, terminated, deployment.StateTerminated),
		t(deployment.PhaseBeginTerminating, deployment.StatePending, terminated, deployment.StateTerminating),

		t(deployment.PhaseBeginRollingBack, deployment.StateDeploying, ready, deployment.StateRollingBack),
		t(deployment.PhaseFinishDeploying, deployment.StateDeploying, ready, deployment.StateReady),
		t(deployment.PhaseForce, deployment.StateDeploying, terminated, deployment.StateTerminated),
		t(deployment.PhaseBeginTerminating, deployment.StateDeploying, terminated, deployment.StateTerminating),

		t(deployment.PhaseFinishRollingBack, deployment.StateRollingBack, ready, deployment.StateReady),
		t(deployment.PhaseForce, deployment.StateRollingBack, terminated, deployment.StateTerminated),
		t(deployment.PhaseBeginTerminating, deployment.StateRollingBack, terminated, deployment.StateTerminating),

		t(deployment.PhaseBeginDeploying, deployment.StateReady, ready, deployment.StateDeploying),
		t(deployment.PhaseForce, deployment.StateReady, terminated, deployment.StateTerminated),
		t(deployment.PhaseBeginTerminating, deployment.StateReady, terminated, deployment.StateTerminating),

		t(deployment.PhaseForce, deployment.StateTerminating, terminated, deployment.StateTerminated),
		t(deployment.PhaseFinishTerminating, deployment.StateTerminating, terminated, deployment.StateTerminated),
	}
}

// defaultAddressRereadAfter is the default of Options.AddressRereadAfter. A cluster answers for
// a written route within seconds.
const defaultAddressRereadAfter = 250 * time.Millisecond

// defaultAddressRereadFor is the default of Options.AddressRereadFor. It is half of the default
// time of one write of an address, which the writes and the reads take the rest of.
const defaultAddressRereadFor = 5 * time.Second

// Options are what the Machine calls outside the database. With no Addresses no address is
// written.
type Options struct {
	Addresses Addresses
	// WebUIOrigins are the origins the addresses of authenticated use allow.
	WebUIOrigins []string
	// AddressRereadAfter is the wait before a written address the cluster has not answered for is
	// read again. Each later wait is twice the one before. Zero means 250ms.
	AddressRereadAfter time.Duration
	// AddressRereadFor is the most the waits of one write add up to, within the time of the
	// write (the store's Options.AddressTimeout). Zero means 5s.
	AddressRereadFor time.Duration
}

// New returns the Machine on store.
func New(store Store, opts Options) (*Machine, error) {
	switch {
	case store == nil:
		return nil, errors.New("deployment machine: store is required")
	case opts.AddressRereadAfter < 0:
		return nil, errors.New("deployment machine: the wait before an address is read again is negative")
	case opts.AddressRereadFor < 0:
		return nil, errors.New("deployment machine: the time an address is read again for is negative")
	}
	reread := rereads{
		after: cmp.Or(opts.AddressRereadAfter, defaultAddressRereadAfter),
		total: cmp.Or(opts.AddressRereadFor, defaultAddressRereadFor),
	}
	m := &Machine{store: store}
	for _, t := range transitions() {
		m.steps = append(m.steps, move{store: store, t: t})
	}
	m.actions = []reconcile.Action[deployment.State, deployment.DesiredState]{
		prepare{store: store},
		shift{store: store},
		rollback{store: store},
	}
	if opts.Addresses != nil {
		for _, from := range []deployment.State{deployment.StateReady, deployment.StateDeploying, deployment.StateRollingBack} {
			m.actions = append(m.actions,
				writeAddress{store: store, addresses: opts.Addresses, origins: opts.WebUIOrigins, reread: reread, from: from})
		}
	}
	if store.HasMetrics() {
		m.actions = append(m.actions,
			autoScale{store: store, from: deployment.StateReady},
			autoScale{store: store, from: deployment.StateDeploying})
	}
	return m, nil
}

// Type returns the deployment.
func (m *Machine) Type() entity.Type { return deployment.Type() }

// Current reads the rows of the deployments of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := deploymentIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.CurrentDeployments(ctx, list)
}

// Steps returns the transitions of the deployment.
func (m *Machine) Steps() []reconcile.Step[deployment.State, deployment.DesiredState] {
	return m.steps
}

// Actions returns the Actions of the deployment.
func (m *Machine) Actions() []reconcile.Action[deployment.State, deployment.DesiredState] {
	return m.actions
}

func deploymentIDs(ids []entity.RuntimeID) ([]entity.DeploymentID, error) {
	out := make([]entity.DeploymentID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.DeploymentKind](r)
		if err != nil {
			return nil, fmt.Errorf("deployment machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]entity.DeploymentID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return deploymentIDs(ids)
}

func runtimeIDs(ids []entity.DeploymentID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func backoff(b reconcile.Backoff) deployment.Backoff {
	return deployment.Backoff{Base: b.Base, Max: b.Max}
}

// scan converts the arguments of the Candidates of an Action.
func scan(b reconcile.Backoff, skip []entity.RuntimeID, limit int) (deployment.Scan[entity.DeploymentKind], error) {
	ids, err := deploymentIDs(skip)
	if err != nil {
		return deployment.Scan[entity.DeploymentKind]{}, err
	}
	return deployment.Scan[entity.DeploymentKind]{Backoff: backoff(b), Skip: ids, Limit: limit}, nil
}

// results gives each row of rows the kind for the id it has in done, and Stale otherwise.
func results(rows []Row, done []entity.DeploymentID, kind reconcile.ResultKind) []reconcile.Result {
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
