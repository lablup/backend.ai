package sessionmachine

import (
	"context"
	"errors"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// ActionSet is the Actions of the session and of the kernel.
type ActionSet struct {
	Sessions []reconcile.Action[session.State, session.DesiredState]
	Kernels  []reconcile.Action[session.KernelState, session.KernelDesired]
}

// Actions returns the Actions of the session and of the kernel on rt.
func Actions(store Store, rt Runtime) (ActionSet, error) {
	if store == nil || rt == nil {
		return ActionSet{}, errors.New("session actions: store and runtime are required")
	}
	sessions := []reconcile.Action[session.State, session.DesiredState]{
		requestAction{store: store, rt: rt, phase: session.PhasePrepareKernels, state: session.StatePreparing},
		requestAction{store: store, rt: rt, phase: session.PhaseCreateKernels, state: session.StateCreating},
		requestAction{store: store, rt: rt, phase: session.PhaseTerminateKernels, state: session.StateStopping},
		requestAction{store: store, rt: rt, phase: session.PhaseTerminateKernels, state: session.StateTerminating},
	}
	var kernels []reconcile.Action[session.KernelState, session.KernelDesired]
	for _, st := range []session.KernelState{session.KernelPreparing, session.KernelCreating, session.KernelRunning, session.KernelTerminating} {
		kernels = append(kernels, observeAction{store: store, rt: rt, state: st})
	}
	return ActionSet{Sessions: sessions, Kernels: kernels}, nil
}

// requestAction asks the runtime for the kernels of the sessions in state: the images, the
// creation or the termination.
type requestAction struct {
	store Store
	rt    Runtime
	phase string
	state session.State
}

func (a requestAction) Phase() string        { return a.phase }
func (a requestAction) State() session.State { return a.state }

func (a requestAction) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	skipped, err := sessionIDs(skip)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ActionCandidates(ctx, session.ActionScan{Scan: session.Scan{Base: b.Base, Maximum: b.Max, Limit: limit}, Phase: a.phase, State: a.state, Skip: skipped})
	if err != nil {
		return nil, err
	}
	return sessionRuntimeIDs(ids), nil
}

// Apply asks the runtime for each kernel and records the answers. A session with no kernel to
// ask for is Stale, one whose call failed is Retry, one whose kernel the runtime gave up on is
// Applied, and any other is Done.
func (a requestAction) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	list, err := sessionIDs(ids)
	if err != nil {
		return nil, err
	}
	answers, err := a.ask(ctx, list)
	if err != nil {
		return nil, err
	}
	asked := make(map[entity.SessionID]struct{}, len(answers))
	for _, ans := range answers {
		asked[ans.SessionID] = struct{}{}
	}
	out, err := a.store.RecordAnswers(ctx, session.Answers{Phase: a.phase, State: a.state, IDs: list, List: answers})
	if err != nil {
		return nil, err
	}
	retry, applied := idSet(out.Retry), idSet(out.Applied)
	res := make([]reconcile.Result, 0, len(rows))
	for i, r := range rows {
		kind := reconcile.Done
		switch _, wasAsked := asked[list[i]]; {
		case !wasAsked:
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

// ask sends the requests of the phase to the runtime, one for each kernel.
func (a requestAction) ask(ctx context.Context, ids []entity.SessionID) ([]session.Answer, error) {
	switch a.phase {
	case session.PhasePrepareKernels:
		reqs, err := a.store.PrepareRequests(ctx, ids)
		if err != nil {
			return nil, err
		}
		out := make([]session.Answer, 0, len(reqs))
		for _, r := range reqs {
			reply, err := a.rt.PrepareKernel(ctx, r)
			out = append(out, answer(session.KernelRef{Kernel: r.Kernel, SessionID: r.SessionID}, reply, err))
		}
		return out, nil
	case session.PhaseCreateKernels:
		reqs, err := a.store.KernelRequests(ctx, ids)
		if err != nil {
			return nil, err
		}
		out := make([]session.Answer, 0, len(reqs))
		for _, r := range reqs {
			reply, err := a.rt.CreateKernel(ctx, r)
			out = append(out, answer(session.KernelRef{Kernel: r.Kernel, SessionID: r.SessionID}, reply, err))
		}
		return out, nil
	default:
		refs, err := a.store.TerminateRequests(ctx, ids)
		if err != nil {
			return nil, err
		}
		out := make([]session.Answer, 0, len(refs))
		for _, r := range refs {
			out = append(out, answer(r, session.Reply{}, a.rt.TerminateKernel(ctx, session.KernelTarget{Name: r.Kernel.String(), EnvironmentID: r.EnvironmentID})))
		}
		return out, nil
	}
}

// answer is the answer of one call: a failed call is retried, whatever the reply.
func answer(ref session.KernelRef, reply session.Reply, err error) session.Answer {
	if err != nil {
		return session.Answer{KernelRef: ref, Err: err.Error()}
	}
	return session.Answer{KernelRef: ref, Reply: reply}
}

// observeAction reads the report of the runtime for the kernels in state.
type observeAction struct {
	store Store
	rt    Runtime
	state session.KernelState
}

func (a observeAction) Phase() string              { return session.PhaseObserve }
func (a observeAction) State() session.KernelState { return a.state }

func (a observeAction) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	skipped, err := kernelIDs(skip)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ObserveCandidates(ctx, session.ObserveScan{Scan: session.Scan{Base: b.Base, Maximum: b.Max, Limit: limit}, State: a.state, Skip: skipped})
	if err != nil {
		return nil, err
	}
	return kernelRuntimeIDs(ids), nil
}

// Apply records the report of each kernel. A kernel the runtime does not know is observed as
// terminated when it is running or terminating, and left alone otherwise: the runtime may not
// have taken the request yet. In preparing and creating, an absent report with a wait reason is
// recorded as it is, so the reason the kernel waits stays in the observation. It returns Applied
// for a kernel whose observed state changed and Done for any other.
func (a observeAction) Apply(ctx context.Context, rows []KernelRow) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	kernels, err := kernelIDs(ids)
	if err != nil {
		return nil, err
	}
	targets, err := a.store.KernelTargets(ctx, kernels)
	if err != nil {
		return nil, err
	}
	reports, err := a.rt.Observe(ctx, targets)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var record []session.KernelReport
	for _, r := range reports {
		if r.State == session.ObservedAbsent {
			waiting := a.state == session.KernelPreparing || a.state == session.KernelCreating
			switch {
			case waiting && r.WaitReason != "":
			case a.state == session.KernelRunning || a.state == session.KernelTerminating:
				r.State, r.At, r.WaitReason = session.ObservedTerminated, now, ""
			default:
				continue
			}
		}
		record = append(record, r)
	}
	changed, err := a.store.RecordObservations(ctx, record)
	if err != nil {
		return nil, err
	}
	set := make(map[entity.RuntimeID]struct{}, len(changed))
	for _, id := range changed {
		set[entity.RuntimeID{Type: kernelType(), UUID: id.UUID()}] = struct{}{}
	}
	res := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Done
		if _, ok := set[r.ID]; ok {
			kind = reconcile.Applied
		}
		res = append(res, reconcile.Result{Kind: kind})
	}
	return res, nil
}
