package sessionmachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the desired state of one session.
type Row = worker.Row[session.State, session.DesiredState]

// KernelRow is the state of one kernel.
type KernelRow = worker.Row[session.KernelState, session.KernelDesired]

// Store is the store of the Machines (`store/worker/session`).
type Store interface {
	Current(ctx context.Context, ids []entity.SessionID) ([]Row, error)
	Candidates(ctx context.Context, t session.Transition, sc session.Scan) ([]entity.SessionID, error)
	Apply(ctx context.Context, t session.Transition, ids []entity.SessionID, waitTimeout time.Duration) (session.Outcome, error)

	CurrentKernels(ctx context.Context, ids []entity.KernelID) ([]KernelRow, error)
	KernelCandidates(ctx context.Context, t session.KernelTransition, sc session.Scan) ([]entity.KernelID, error)
	ApplyKernel(ctx context.Context, t session.KernelTransition, ids []entity.KernelID) (session.KernelOutcome, error)

	ActionCandidates(ctx context.Context, a session.ActionScan) ([]entity.SessionID, error)
	PrepareRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRequest, error)
	KernelRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRequest, error)
	TerminateRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRef, error)
	// KernelTargets returns the target of each kernel of ids that exists.
	KernelTargets(ctx context.Context, ids []entity.KernelID) ([]session.KernelTarget, error)
	RecordAnswers(ctx context.Context, a session.Answers) (session.ActionOutcome, error)
	ObserveCandidates(ctx context.Context, o session.ObserveScan) ([]entity.KernelID, error)
	// ReleaseCandidates returns the ended kernels the runtime may still hold objects of.
	ReleaseCandidates(ctx context.Context, o session.ObserveScan) ([]entity.KernelID, error)
	// MarkReleased records that the runtime holds nothing of the kernels.
	MarkReleased(ctx context.Context, ids []entity.KernelID) error
	RecordObservations(ctx context.Context, reports []session.KernelReport) ([]entity.KernelID, error)
}

// Runtime is the runtime that runs the kernels. Every request is idempotent: a kernel is named
// by its id, so asking again for what exists has no effect. The runtime of the worker has one
// runtime for each execution environment, so every call names the environment: a request
// carries it in `KernelRequest.EnvironmentID` and the other calls in a `KernelTarget`.
type Runtime interface {
	PrepareKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error)
	CreateKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error)
	TerminateKernel(ctx context.Context, t session.KernelTarget) error
	// ReleaseSession deletes what the run t.Run left, once all its kernels ended and were
	// terminated.
	ReleaseSession(ctx context.Context, t session.KernelTarget) error
	// Observe returns the report of each kernel of targets; a kernel the runtime knows nothing
	// of has the state absent. A kernel the runtime cannot answer for (its environment is not
	// ready) is left out of the answer, and is not absent.
	Observe(ctx context.Context, targets []session.KernelTarget) ([]session.KernelReport, error)
	// ConfirmAbsent returns the names of the kernels of targets the runtime holds nothing of, as
	// read from the runtime itself and not from a cache, which may be behind. A kernel it cannot
	// read is left out.
	ConfirmAbsent(ctx context.Context, targets []session.KernelTarget) ([]string, error)
}

// DefaultWaitTimeout is how long a session may stay in preparing or creating before `fail`
// moves it to terminating, unless its current kernels are all in the next state.
const DefaultWaitTimeout = 10 * time.Minute

// Options tunes the Machine.
type Options struct {
	// WaitTimeout is how long a session may stay in preparing or creating, counted from the
	// time of its last state change, before `fail` moves it. Zero means DefaultWaitTimeout, not
	// no timeout: the store reads zero as off, so the Machine never passes it. A session whose
	// current kernels are all in the next state is not timed out.
	WaitTimeout time.Duration
}

// Machine is the Machine of the session. Build it with New.
type Machine struct {
	store   Store
	actions []reconcile.Action[session.State, session.DesiredState]
	steps   []reconcile.Step[session.State, session.DesiredState]
}

// New returns the Machine on store. actions are the Actions it runs, none without a runtime.
func New(store Store, opts Options, actions ...reconcile.Action[session.State, session.DesiredState]) (*Machine, error) {
	if store == nil {
		return nil, errors.New("session machine: store is required")
	}
	if opts.WaitTimeout < 0 {
		return nil, errors.New("session machine: wait timeout must not be negative")
	}
	if opts.WaitTimeout == 0 {
		opts.WaitTimeout = DefaultWaitTimeout
	}
	m := &Machine{store: store, actions: actions}
	for _, t := range session.Transitions() {
		m.steps = append(m.steps, step{store: store, t: t, waitTimeout: opts.WaitTimeout})
	}
	return m, nil
}

// Type returns the session.
func (m *Machine) Type() entity.Type { return session.Type() }

// Current reads the rows of the sessions of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := sessionIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Steps of session.Transitions, in priority order.
func (m *Machine) Steps() []reconcile.Step[session.State, session.DesiredState] { return m.steps }

// Actions returns the Actions of the Machine.
func (m *Machine) Actions() []reconcile.Action[session.State, session.DesiredState] {
	return m.actions
}

func sessionIDs(ids []entity.RuntimeID) ([]entity.SessionID, error) {
	out := make([]entity.SessionID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.SessionKind](r)
		if err != nil {
			return nil, fmt.Errorf("session machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func sessionRuntimeIDs(ids []entity.SessionID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

// step is one transition of a session.
type step struct {
	store       Store
	t           session.Transition
	waitTimeout time.Duration
}

func (s step) Transition() session.Transition { return s.t }

func (s step) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.Candidates(ctx, s.t, session.Scan{Base: b.Base, Maximum: b.Max, Limit: limit, WaitTimeout: s.waitTimeout})
	if err != nil {
		return nil, err
	}
	return sessionRuntimeIDs(ids), nil
}

// Apply returns Done for a moved session, Wait for a session that waits for a limit or for
// room on an agent, and Stale for any other.
func (s step) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	list, err := sessionIDs(ids)
	if err != nil {
		return nil, err
	}
	out, err := s.store.Apply(ctx, s.t, list, s.waitTimeout)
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

func idSet(ids []entity.SessionID) map[entity.RuntimeID]struct{} {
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
