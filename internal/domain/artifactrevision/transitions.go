package artifactrevision

import "github.com/lablup/backend.ai/internal/domain/worker"

// The phases of the transitions the worker applies.
const (
	PhaseBeginImport     = "begin_import"
	PhaseBeginVerify     = "begin_verify"
	PhaseFailPull        = "fail_pull"
	PhaseFinishImport    = "finish_import"
	PhaseRequestApproval = "request_approval"
	PhaseFailVerify      = "fail_verify"
	PhaseBeginCleanup    = "begin_cleanup"
	PhaseFinishCleanup   = "finish_cleanup"
	PhaseApprove         = "approve"
	PhaseReject          = "reject"
	PhaseRequestImport   = "request_import"
)

// Kind is what a Rule does to the row besides moving its state.
type Kind int

const (
	// Move changes the state. Fail is a Move whose cause is a failed observation.
	Move Kind = iota
	// Fail changes the state because the work failed: the history row has the result
	// failure and the message of the observation.
	Fail
	// FinishImport records digest, size and verification result of the observation.
	FinishImport
	// FinishCleanup clears the place of the files and the import id.
	FinishCleanup
)

// Rule is a transition the worker applies to a revision with the condition it reads: whether
// the artifact must be ready, and the states the storage operation named by Object must
// report (none: no observation is needed). Registers names the storage operation the
// transition registers in runtime_objects when it moves the row.
type Rule struct {
	Transition worker.Transition[State, DesiredState]
	Kind       Kind
	NeedsReady bool
	Object     ObjectKind
	Observed   []string
	Registers  ObjectKind
}

// ObjectKind tells the storage operation of a revision: the import or the cleanup.
type ObjectKind int

const (
	NoObject ObjectKind = iota
	ImportObject
	CleanupObject
)

// Suffix is added to the import id to name the object.
func (k ObjectKind) Suffix() string {
	if k == CleanupObject {
		return CleanupSuffix
	}
	return ""
}

// Rules returns the transitions the worker applies. The API writes request_import,
// cancel_pending, approve and reject. requireApproval chooses request_approval in place of
// finish_import for a verified import.
func Rules(requireApproval bool) []Rule {
	t := func(phase string, from State, desired DesiredState, to State) worker.Transition[State, DesiredState] {
		return worker.Transition[State, DesiredState]{Phase: phase, From: from, Desired: desired, To: to}
	}
	finish := Rule{
		Transition: t(PhaseFinishImport, StateVerifying, DesiredAvailable, StateAvailable),
		Kind:       FinishImport, Object: ImportObject, Observed: []string{ObservedCompleted},
	}
	if requireApproval {
		finish.Transition = t(PhaseRequestApproval, StateVerifying, DesiredAvailable, StateNeedsApproval)
	}
	rules := []Rule{
		{Transition: t(PhaseBeginImport, StateScanned, DesiredAvailable, StatePulling), NeedsReady: true, Registers: ImportObject},
		{Transition: t(PhaseBeginVerify, StatePulling, DesiredAvailable, StateVerifying), Object: ImportObject, Observed: []string{ObservedVerifying, ObservedCompleted}},
		{Transition: t(PhaseFailPull, StatePulling, DesiredAvailable, StateFailed), Kind: Fail, Object: ImportObject, Observed: []string{ObservedFailed}},
		finish,
		{Transition: t(PhaseFailVerify, StateVerifying, DesiredAvailable, StateFailed), Kind: Fail, Object: ImportObject, Observed: []string{ObservedFailed}},
	}
	for _, from := range []State{StatePulling, StateVerifying, StateNeedsApproval, StateAvailable, StateFailed, StateRejected} {
		rules = append(rules, Rule{Transition: t(PhaseBeginCleanup, from, DesiredScanned, StateCleaning), Registers: CleanupObject})
	}
	return append(rules, Rule{
		Transition: t(PhaseFinishCleanup, StateCleaning, DesiredScanned, StateScanned),
		Kind:       FinishCleanup, Object: CleanupObject, Observed: []string{ObservedCleaned},
	})
}
