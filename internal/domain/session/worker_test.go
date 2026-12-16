package session_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestTransitionsAreUniqueByFromDesiredAndPhase(t *testing.T) {
	type key struct {
		from    session.State
		desired session.DesiredState
		phase   string
	}
	seen := map[key]bool{}
	for _, tr := range session.Transitions() {
		k := key{tr.From, tr.Desired, tr.Phase}
		if seen[k] {
			t.Fatalf("duplicate transition %v", k)
		}
		seen[k] = true
	}
}

func TestForceTerminateComesFirstFromEveryUnfinishedState(t *testing.T) {
	type key struct {
		from    session.State
		desired session.DesiredState
	}
	var order []key
	for _, tr := range session.Transitions() {
		k := key{tr.From, tr.Desired}
		if slices.Contains(order, k) {
			continue
		}
		order = append(order, k)
		if tr.Desired == session.DesiredTerminated && tr.Phase != session.PhaseForceTerminate {
			t.Fatalf("first transition from %s with desired terminated = %s, want force_terminate", tr.From, tr.Phase)
		}
	}
}

func TestNoTransitionLeavesAFinishedState(t *testing.T) {
	for _, tr := range session.Transitions() {
		if tr.From == session.StateTerminated || tr.From == session.StateCancelled {
			t.Fatalf("transition %s leaves the finished state %s", tr.Phase, tr.From)
		}
	}
}

func TestKernelTransitionsAreUniqueAndEndInAnOrderedState(t *testing.T) {
	seen := map[string]bool{}
	for _, tr := range session.KernelTransitions() {
		k := tr.Phase + "/" + string(tr.From)
		if seen[k] {
			t.Fatalf("duplicate kernel transition %s", k)
		}
		seen[k] = true
		if tr.From.Finished() {
			t.Fatalf("kernel transition %s leaves the finished state %s", tr.Phase, tr.From)
		}
	}
}
