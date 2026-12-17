package networkmachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the purge request of one network.
type Row = worker.Row[network.State, network.DesiredState]

// Store is the store of the Machine (`store/worker/network`).
type Store interface {
	Current(ctx context.Context, ids []entity.NetworkID) ([]Row, error)
	Candidates(ctx context.Context, t network.Transition, sc network.Scan) ([]entity.NetworkID, error)
	Apply(ctx context.Context, t network.Transition, ids []entity.NetworkID) (network.Outcome, error)
	Purge(ctx context.Context, ids []entity.NetworkID) (network.Outcome, error)

	ActionCandidates(ctx context.Context, a network.ActionScan) ([]entity.NetworkID, error)
	Requests(ctx context.Context, ids []entity.NetworkID, register bool) ([]network.Request, error)
	RecordAnswers(ctx context.Context, a network.Answers) (network.ActionOutcome, error)
	RecordObservations(ctx context.Context, reports []network.Report, at time.Time) ([]entity.NetworkID, error)
}

// Runtime is the runtime that runs the networks. Every request is idempotent: a network is
// named by its id. The runtime of the worker has one runtime for each execution environment,
// so every call names the environment: a create in `Request.EnvironmentID` and the other calls
// in a `Target`.
type Runtime interface {
	CreateNetwork(ctx context.Context, r network.Request) (network.Reply, error)
	PurgeNetwork(ctx context.Context, t network.Target) error
	// Observe returns the report of each network of targets; a network the runtime knows
	// nothing of has the state absent. A network the runtime cannot answer for (its environment
	// is not ready) is left out of the answer, and is not absent.
	Observe(ctx context.Context, targets []network.Target) ([]network.Report, error)
}

// Machine is the Machine of the network. Build it with New.
type Machine struct {
	store   Store
	steps   []reconcile.Step[network.State, network.DesiredState]
	actions []reconcile.Action[network.State, network.DesiredState]
}

// New returns the Machine on store. With a runtime it also runs the Actions.
func New(store Store, rt Runtime) (*Machine, error) {
	if store == nil {
		return nil, errors.New("network machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range network.Transitions() {
		m.steps = append(m.steps, step{store: store, t: t})
	}
	if rt != nil {
		m.actions = []reconcile.Action[network.State, network.DesiredState]{
			action{store: store, rt: rt, phase: network.PhaseCreateObject, state: network.StateCreating},
			action{store: store, rt: rt, phase: network.PhasePurgeObject, state: network.StatePurging},
		}
	}
	return m, nil
}

// Type returns the network.
func (m *Machine) Type() entity.Type { return network.Type() }

// Current reads the rows of the networks of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := networkIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Steps of network.Transitions.
func (m *Machine) Steps() []reconcile.Step[network.State, network.DesiredState] { return m.steps }

// Actions returns the Actions of the Machine, none without a runtime.
func (m *Machine) Actions() []reconcile.Action[network.State, network.DesiredState] {
	return m.actions
}

func networkIDs(ids []entity.RuntimeID) ([]entity.NetworkID, error) {
	out := make([]entity.NetworkID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.NetworkKind](r)
		if err != nil {
			return nil, fmt.Errorf("network machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func runtimeIDs(ids []entity.NetworkID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func idSet(ids []entity.NetworkID) map[entity.RuntimeID]struct{} {
	out := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		out[id.Runtime()] = struct{}{}
	}
	return out
}

func has(set map[entity.RuntimeID]struct{}, id entity.RuntimeID) bool {
	_, ok := set[id]
	return ok
}

// step is one transition of a network.
type step struct {
	store Store
	t     network.Transition
}

func (s step) Transition() network.Transition { return s.t }

func (s step) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.Candidates(ctx, s.t, network.Scan{Base: b.Base, Maximum: b.Max, Limit: limit})
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved or deleted network, Wait for one an unfinished session names,
// and Stale for any other.
func (s step) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	list, err := networkIDs(ids)
	if err != nil {
		return nil, err
	}
	var out network.Outcome
	if s.t.Removes {
		out, err = s.store.Purge(ctx, list)
	} else {
		out, err = s.store.Apply(ctx, s.t, list)
	}
	if err != nil {
		return nil, err
	}
	moved, waiting := idSet(out.Moved), idSet(out.Waiting)
	res := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		switch {
		case has(moved, r.ID):
			kind = reconcile.Done
		case has(waiting, r.ID):
			kind = reconcile.Wait
		}
		res = append(res, reconcile.Result{Kind: kind})
	}
	return res, nil
}

// action asks the runtime to create or delete the networks in state, and records its report.
type action struct {
	store Store
	rt    Runtime
	phase string
	state network.State
}

func (a action) Phase() string        { return a.phase }
func (a action) State() network.State { return a.state }

func (a action) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	skipped, err := networkIDs(skip)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ActionCandidates(ctx, network.ActionScan{Scan: network.Scan{Base: b.Base, Maximum: b.Max, Limit: limit}, Phase: a.phase, Skip: skipped})
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply asks the runtime for each network, records the answers, then the report of the runtime.
func (a action) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	list, err := networkIDs(ids)
	if err != nil {
		return nil, err
	}
	reqs, err := a.store.Requests(ctx, list, a.phase == network.PhaseCreateObject)
	if err != nil {
		return nil, err
	}
	answers := make([]network.Answer, 0, len(reqs))
	targets := make([]network.Target, 0, len(reqs))
	var local []network.Report
	for _, r := range reqs {
		ans := network.Answer{ID: r.ID}
		target := network.Target{Name: r.ID.UUID().String(), EnvironmentID: r.EnvironmentID}
		switch {
		case r.Mixed && a.phase == network.PhaseCreateObject:
			ans.Reply = network.Reply{Rejected: true, Code: network.CodeMixedEnvironments, Message: "the kernels that use the network are placed in more than one execution environment"}
		case r.Mixed:
			// No runtime holds a network of mixed environments: it was never created.
			local = append(local, network.Report{Name: target.Name, State: network.ObservedDeleted})
		case a.phase == network.PhaseCreateObject:
			reply, err := a.rt.CreateNetwork(ctx, r)
			ans.Reply = reply
			if err != nil {
				ans.Err = err.Error()
			}
			targets = append(targets, target)
		default:
			if err := a.rt.PurgeNetwork(ctx, target); err != nil {
				ans.Err = err.Error()
			}
			targets = append(targets, target)
		}
		answers = append(answers, ans)
	}
	out, err := a.store.RecordAnswers(ctx, network.Answers{Phase: a.phase, State: a.state, IDs: list, List: answers})
	if err != nil {
		return nil, err
	}
	reports, err := a.rt.Observe(ctx, targets)
	if err != nil {
		return nil, err
	}
	changed, err := a.record(ctx, append(reports, local...))
	if err != nil {
		return nil, err
	}
	asked, retry := make(map[entity.RuntimeID]struct{}, len(reqs)), idSet(out.Retry)
	for _, r := range reqs {
		asked[r.ID.Runtime()] = struct{}{}
	}
	applied := idSet(append(out.Applied, changed...))
	res := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Done
		switch _, ok := asked[r.ID]; {
		case !ok:
			kind = reconcile.Stale
		case has(retry, r.ID):
			kind = reconcile.Retry
		case has(applied, r.ID):
			kind = reconcile.Applied
		}
		res = append(res, reconcile.Result{Kind: kind})
	}
	return res, nil
}

// record stores the reports. A network the runtime does not know is deleted when the Action
// deletes, and left alone otherwise: the runtime may not have taken the request yet.
func (a action) record(ctx context.Context, reports []network.Report) ([]entity.NetworkID, error) {
	now := time.Now()
	var keep []network.Report
	for _, r := range reports {
		if r.State == network.ObservedAbsent {
			if a.phase != network.PhasePurgeObject {
				continue
			}
			r.State = network.ObservedDeleted
		}
		keep = append(keep, r)
	}
	return a.store.RecordObservations(ctx, keep, now)
}
