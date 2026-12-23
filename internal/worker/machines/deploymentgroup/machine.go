package deploymentgroupmachine

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

type (
	state   = deployment.DeploymentGroupState
	desired = deployment.DesiredState
	groupID = deploymentgroup.DeploymentGroupID
)

// Store is the store of the deployment group Machine (`store/worker/deploymentgroup`).
type Store interface {
	CurrentGroups(ctx context.Context, ids []groupID) ([]deployment.GroupFact, error)
	GroupCandidates(ctx context.Context, q deployment.GroupQuery) ([]groupID, error)
	MoveGroups(ctx context.Context, q deployment.GroupQuery, to state, ids []groupID) ([]groupID, error)
	CreateComponents(ctx context.Context, from state, ids []groupID) (deployment.ComponentsCreated, error)
	MarkReady(ctx context.Context, from state, ids []groupID) ([]groupID, error)
	FailComponents(ctx context.Context, ids []groupID) ([]groupID, error)
	EndComponents(ctx context.Context, from state, ids []groupID) ([]groupID, error)
}

// Machine is the Machine of the deployment group. Build it with New.
type Machine struct {
	store   Store
	steps   []reconcile.Step[state, desired]
	actions []reconcile.Action[state, desired]
}

// New returns the Machine on store.
func New(store Store) (*Machine, error) {
	if store == nil {
		return nil, errors.New("deployment group machine: store is required")
	}
	const (
		ready      = deployment.DesiredReady
		terminated = deployment.DesiredTerminated
	)
	m := &Machine{store: store}
	for _, t := range []worker.Transition[state, desired]{
		{Phase: deployment.PhaseFinishGroupCreating, From: deployment.DeploymentGroupCreating, Desired: ready, To: deployment.DeploymentGroupReady},
		{Phase: deployment.PhaseFailGroupCreating, From: deployment.DeploymentGroupCreating, Desired: ready, To: deployment.DeploymentGroupFailed},
		{Phase: deployment.PhaseBeginTerminating, From: deployment.DeploymentGroupCreating, Desired: terminated, To: deployment.DeploymentGroupTerminating},
		{Phase: deployment.PhaseBeginTerminating, From: deployment.DeploymentGroupReady, Desired: terminated, To: deployment.DeploymentGroupTerminating},
		{Phase: deployment.PhaseBeginTerminating, From: deployment.DeploymentGroupFailed, Desired: terminated, To: deployment.DeploymentGroupTerminating},
		{Phase: deployment.PhaseFinishTerminating, From: deployment.DeploymentGroupTerminating, Desired: terminated, To: deployment.DeploymentGroupTerminated},
	} {
		m.steps = append(m.steps, move{store: store, t: t})
	}
	m.actions = []reconcile.Action[state, desired]{
		create{action{store: store, phase: deployment.PhaseCreateComponents, from: deployment.DeploymentGroupCreating}},
		create{action{store: store, phase: deployment.PhaseCreateComponents, from: deployment.DeploymentGroupReady}},
		markReady{action{store: store, phase: deployment.PhaseMarkReady, from: deployment.DeploymentGroupCreating}},
		markReady{action{store: store, phase: deployment.PhaseMarkReady, from: deployment.DeploymentGroupReady}},
		failComponents{action{store: store, phase: deployment.PhaseFailComponents, from: deployment.DeploymentGroupReady}},
	}
	for _, from := range []state{deployment.DeploymentGroupCreating, deployment.DeploymentGroupReady,
		deployment.DeploymentGroupFailed, deployment.DeploymentGroupTerminating} {
		m.actions = append(m.actions, end{action{store: store, phase: deployment.PhaseEndComponents, from: from}})
	}
	return m, nil
}

// Type returns the deployment group.
func (m *Machine) Type() entity.Type { return deploymentgroup.Kind{}.Type() }

// Current reads the rows of the groups of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]worker.Row[state, desired], error) {
	list, err := groupIDs(ids)
	if err != nil {
		return nil, err
	}
	groups, err := m.store.CurrentGroups(ctx, list)
	if err != nil {
		return nil, err
	}
	out := make([]worker.Row[state, desired], len(groups))
	for i, g := range groups {
		out[i] = worker.Row[state, desired]{ID: g.ID.Runtime(), State: g.State, Desired: g.Desired}
	}
	return out, nil
}

// Steps returns the transitions of the group.
func (m *Machine) Steps() []reconcile.Step[state, desired] { return m.steps }

// Actions returns the Actions of the group.
func (m *Machine) Actions() []reconcile.Action[state, desired] { return m.actions }

func groupIDs(ids []entity.RuntimeID) ([]groupID, error) {
	out := make([]groupID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[deploymentgroup.Kind](r)
		if err != nil {
			return nil, fmt.Errorf("deployment group machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []worker.Row[state, desired]) ([]groupID, error) {
	ids := make([]entity.RuntimeID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return groupIDs(ids)
}

// candidates reads the groups on which the phase of q has work.
func candidates(ctx context.Context, store Store, q deployment.GroupQuery, b reconcile.Backoff) ([]entity.RuntimeID, error) {
	q.Scan.Backoff = deployment.Backoff{Base: b.Base, Max: b.Max}
	ids, err := store.GroupCandidates(ctx, q)
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out, err
}

// results gives each row the kind of the list that has its id, and Stale otherwise.
func results(rows []worker.Row[state, desired], done []groupID, kind reconcile.ResultKind, failed ...groupID) []reconcile.Result {
	kinds := make(map[entity.RuntimeID]reconcile.ResultKind, len(done)+len(failed))
	for _, id := range done {
		kinds[id.Runtime()] = kind
	}
	for _, id := range failed {
		kinds[id.Runtime()] = reconcile.Retry
	}
	out := make([]reconcile.Result, len(rows))
	for i, r := range rows {
		out[i] = reconcile.Result{Kind: reconcile.Stale}
		if k, ok := kinds[r.ID]; ok {
			out[i].Kind = k
		}
	}
	return out
}

// move is a Step that moves a group between two states: the store applies the condition of its
// phase again in the transaction of the move.
type move struct {
	store Store
	t     worker.Transition[state, desired]
}

func (s move) Transition() worker.Transition[state, desired] { return s.t }

func (s move) query() deployment.GroupQuery {
	return deployment.GroupQuery{Phase: s.t.Phase, From: s.t.From}
}

func (s move) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	q := s.query()
	q.Scan.Limit = limit
	return candidates(ctx, s.store, q, b)
}

// Apply returns Done for a moved group and Stale for any other.
func (s move) Apply(ctx context.Context, rows []worker.Row[state, desired]) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.MoveGroups(ctx, s.query(), s.t.To, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved, reconcile.Done), nil
}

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
