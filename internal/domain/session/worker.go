package session

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// The phases of the transitions of a session, which the worker applies.
const (
	PhaseForceTerminate   = "force_terminate"
	PhaseCancel           = "cancel"
	PhaseStop             = "stop"
	PhaseBeginStop        = "begin_stop"
	PhaseBeginTerminate   = "begin_terminate"
	PhaseTerminateStopped = "terminate_stopped"
	PhaseKernelTerminated = "kernel_terminated"
	PhaseFail             = "fail"
	PhaseExpireBatch      = "expire_batch"
	PhaseExpireIdle       = "expire_idle"
	PhaseSchedule         = "schedule"
	PhaseCreate           = "create"
	PhaseRun              = "run"
	PhaseStopped          = "stopped"
	PhaseRestart          = "restart"
	PhaseStart            = "start"
	PhaseTerminate        = "terminate"
)

// The phases of the Actions of a session.
const (
	PhasePrepareKernels   = "prepare_kernels"
	PhaseCreateKernels    = "create_kernels"
	PhaseTerminateKernels = "terminate_kernels"
	// PhaseWriteAddress writes the pending ingress frontends of a session.
	PhaseWriteAddress = "write_address"
)

// CodeAddressUnreached is the code of a session whose cluster could not be asked to write the
// address of an app.
const CodeAddressUnreached = "address_unreached"

// Transition is a transition of a session.
type Transition = worker.Transition[State, DesiredState]

// Transitions returns the transitions the worker applies to a session. Transitions of one
// (From, Desired) are in priority order: a forced termination, a request, the termination of a
// kernel, a failure, a timeout, then the normal progress. The reservation that waits for a
// preemption (`reserve`), the schedule from reserved, the requeue and the preemption
// transitions are not here: they belong to the scheduling BEP. The schedule is Ordered: an
// earlier placement takes the room a later one would read.
func Transitions() []Transition {
	unfinished := []State{
		StatePending, StateReserved, StatePreparing, StateCreating,
		StateRunning, StateStopping, StateTerminating, StateStopped,
	}
	var out []Transition
	for _, from := range unfinished {
		out = append(out, Transition{Phase: PhaseForceTerminate, From: from, Desired: DesiredTerminated, To: StateTerminated})
	}
	out = append(out,
		Transition{Phase: PhaseCancel, From: StatePending, Desired: DesiredTerminated, To: StateCancelled},
		Transition{Phase: PhaseCancel, From: StateReserved, Desired: DesiredTerminated, To: StateCancelled},
		Transition{Phase: PhaseStop, From: StatePending, Desired: DesiredStopped, To: StateStopped},
		Transition{Phase: PhaseStop, From: StateReserved, Desired: DesiredStopped, To: StateStopped},
	)
	for _, from := range []State{StatePreparing, StateCreating, StateRunning} {
		out = append(out, Transition{Phase: PhaseBeginStop, From: from, Desired: DesiredStopped, To: StateStopping})
	}
	for _, from := range []State{StatePreparing, StateCreating, StateRunning, StateStopping} {
		out = append(out, Transition{Phase: PhaseBeginTerminate, From: from, Desired: DesiredTerminated, To: StateTerminating})
	}
	out = append(out, Transition{Phase: PhaseTerminateStopped, From: StateStopped, Desired: DesiredTerminated, To: StateTerminated})
	// With desired stopped, begin_stop above already moves every kernel to terminating, so the
	// transition of the spec for desired stopped never runs and only desired running is listed.
	for _, from := range []State{StatePreparing, StateCreating, StateRunning} {
		out = append(out, Transition{Phase: PhaseKernelTerminated, From: from, Desired: DesiredRunning, To: StateTerminating})
	}
	for _, from := range []State{StatePreparing, StateCreating} {
		out = append(out, Transition{Phase: PhaseFail, From: from, Desired: DesiredRunning, To: StateTerminating})
	}
	out = append(out,
		Transition{Phase: PhaseExpireBatch, From: StateRunning, Desired: DesiredRunning, To: StateTerminating},
		Transition{Phase: PhaseExpireIdle, From: StateRunning, Desired: DesiredRunning, To: StateTerminating},
		Transition{Phase: PhaseSchedule, From: StatePending, Desired: DesiredRunning, To: StatePreparing, Ordered: true},
		Transition{Phase: PhaseCreate, From: StatePreparing, Desired: DesiredRunning, To: StateCreating},
		Transition{Phase: PhaseRun, From: StateCreating, Desired: DesiredRunning, To: StateRunning},
		Transition{Phase: PhaseStopped, From: StateStopping, Desired: DesiredStopped, To: StateStopped},
		Transition{Phase: PhaseRestart, From: StateStopping, Desired: DesiredRunning, To: StatePending},
		Transition{Phase: PhaseStart, From: StateStopped, Desired: DesiredRunning, To: StatePending},
	)
	for _, d := range []DesiredState{DesiredRunning, DesiredStopped, DesiredTerminated} {
		out = append(out, Transition{Phase: PhaseTerminate, From: StateTerminating, Desired: d, To: StateTerminated})
	}
	return out
}

// HoldingStates returns the states of a session that counts against the limits of a resource
// policy: the session has its resources reserved or in use.
func HoldingStates() []State {
	return []State{StateReserved, StatePreparing, StateCreating, StateRunning, StateStopping, StateTerminating}
}

// KernelState is the state of a kernel. A kernel has no desired state: the session
// requests, and the worker moves the kernel with the session or with what the runtime
// reports.
type KernelState string

// The kernel states.
const (
	KernelPending     KernelState = "pending"
	KernelPreparing   KernelState = "preparing"
	KernelPrepared    KernelState = "prepared"
	KernelCreating    KernelState = "creating"
	KernelRunning     KernelState = "running"
	KernelTerminating KernelState = "terminating"
	KernelTerminated  KernelState = "terminated"
	KernelCancelled   KernelState = "cancelled"
)

// Finished reports whether the kernel reached an end state.
func (s KernelState) Finished() bool { return s == KernelTerminated || s == KernelCancelled }

// KernelDesired is the desired state of a kernel, which has none. The empty value is the
// only one.
type KernelDesired string

// The phases of the transitions of a kernel, which the worker applies when the runtime
// reports a change.
const (
	PhasePrepared      = "prepared"
	PhaseKernelRun     = "run"
	PhaseSelfTerminate = "self_terminate"
	PhaseKernelEnd     = "terminate"
	PhaseObserve       = "observe"
	// PhaseRelease is the Action that deletes what the runtime still holds of a kernel that ended
	// on its own.
	PhaseRelease = "release_kernels"
)

// KernelTransition is a transition of a kernel.
type KernelTransition = worker.Transition[KernelState, KernelDesired]

// KernelTransitions returns the transitions of a kernel that a report of the runtime causes.
// The transitions the session causes (the kernel follows its session) are written by the
// transition of the session.
func KernelTransitions() []KernelTransition {
	return []KernelTransition{
		{Phase: PhasePrepared, From: KernelPreparing, To: KernelPrepared},
		{Phase: PhaseKernelRun, From: KernelCreating, To: KernelRunning},
		{Phase: PhaseSelfTerminate, From: KernelCreating, To: KernelTerminated},
		{Phase: PhaseSelfTerminate, From: KernelRunning, To: KernelTerminated},
		{Phase: PhaseKernelEnd, From: KernelTerminating, To: KernelTerminated},
	}
}

// Outcome is what a store operation did for the sessions of one Step: the sessions it moved and
// the sessions that wait for a limit or for room on an agent. A session in neither is stale.
type Outcome struct {
	Moved   []entity.SessionID
	Waiting []entity.SessionID
}

// KernelOutcome is what a store operation did for the kernels of one Step. A kernel not moved is
// stale.
type KernelOutcome struct {
	Moved []entity.KernelID
}

// Scan is what a candidate query is asked: the backoff of a failure row, the most rows to
// return and, for the transition `fail`, how long a session may stay in preparing or creating
// before it fails (zero turns the timeout off).
type Scan struct {
	Base    time.Duration
	Maximum time.Duration
	Limit   int
	// WaitTimeout is the wait timeout of the transition `fail`. Zero turns the timeout off in
	// the store; the Machine fills it from Options.WaitTimeout, where zero means the default.
	WaitTimeout time.Duration
}

// ActionScan is the scan of an Action of a session in State, which leaves out Skip.
type ActionScan struct {
	Scan
	Phase string
	State State
	Skip  []entity.SessionID
}

// ObserveScan is the scan of the observe Action of a kernel in State, which leaves out Skip.
type ObserveScan struct {
	Scan
	State KernelState
	Skip  []entity.KernelID
}

// Answers are the answers of the runtime to the requests of an Action of the sessions IDs in
// State.
type Answers struct {
	Phase string
	State State
	IDs   []entity.SessionID
	List  []Answer
}
