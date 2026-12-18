package workersession_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

func releaseScan() session.ObserveScan {
	return session.ObserveScan{Scan: session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10}, State: session.KernelTerminated}
}

func kernelID(id uuid.UUID) entity.KernelID { return entity.NewFieldID[entity.KernelKind](id) }

// end makes the kernel terminated.
func end(e *sessiontest.Env, kernel uuid.UUID) {
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = 'terminated', terminated_at = now() WHERE id = @id`, pgx.NamedArgs{"id": kernel})
	})
}

// session makes the session of the kernels the state.
func endSessionOf(e *sessiontest.Env, state string, kernels ...uuid.UUID) {
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = @state WHERE id IN (SELECT session_id FROM kernels WHERE id = ANY(@ids))`,
			pgx.NamedArgs{"state": state, "ids": kernels})
	})
}

func releaseSet(t *testing.T, s interface {
	ReleaseCandidates(ctx context.Context, o session.ObserveScan) ([]entity.KernelID, error)
}) map[entity.KernelID]bool {
	t.Helper()
	got, err := s.ReleaseCandidates(t.Context(), releaseScan())
	if err != nil {
		t.Fatal(err)
	}
	out := map[entity.KernelID]bool{}
	for _, id := range got {
		out[id] = true
	}
	return out
}

// A terminated kernel whose release is not recorded is a candidate once its session ends or the
// kernel is of an earlier generation, whatever way it ended (on its own, absent, or before the
// request of its termination reached the runtime). A kernel whose release is recorded, and one of
// a session that still runs, are not.
func TestReleaseCandidatesAreTheTerminatedKernelsWhoseReleaseIsNotRecorded(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	_, ended := e.AddSession(e.GroupA, "ended")
	_, released := e.AddSession(e.GroupA, "released")
	_, running := e.AddSession(e.GroupA, "running")
	_, stale := e.AddSession(e.GroupA, "stale")
	for _, k := range []uuid.UUID{ended, released, running, stale} {
		end(e, k)
	}
	endSessionOf(e, "terminating", ended, released)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET is_current = false WHERE id = @id`, pgx.NamedArgs{"id": stale})
	})
	if err := s.MarkReleased(t.Context(), []entity.KernelID{kernelID(released)}); err != nil {
		t.Fatal(err)
	}

	got := releaseSet(t, s)
	if len(got) != 2 || !got[kernelID(ended)] || !got[kernelID(stale)] {
		t.Fatalf("candidates = %v, want the ended kernel and the stale one", got)
	}
	if err := s.MarkReleased(t.Context(), []entity.KernelID{kernelID(ended), kernelID(stale)}); err != nil {
		t.Fatal(err)
	}
	if got := releaseSet(t, s); len(got) != 0 {
		t.Fatalf("candidates after the mark = %v, want none", got)
	}
}

// The target of a kernel asks the release to delete the PodGroup only for a current kernel of a
// session that ends: a kernel of an earlier generation, and a kernel of a session that runs, leave
// it.
func TestKernelTargetsDeleteThePodGroupOfAnEndingSessionForCurrentKernelsOnly(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	_, ending := e.AddSession(e.GroupA, "ending")
	_, earlier := e.AddSession(e.GroupA, "earlier")
	_, running := e.AddSession(e.GroupA, "running")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = 'terminating' WHERE id IN (SELECT session_id FROM kernels WHERE id = ANY(@ids))`,
			pgx.NamedArgs{"ids": []uuid.UUID{ending, earlier}})
		e.Exec(tx, `UPDATE kernels SET is_current = false WHERE id = @id`, pgx.NamedArgs{"id": earlier})
	})
	e.Tx(func(tx pgx.Tx) {
		e.AddAgent(agentA(), e.GroupA, 1)
		e.Exec(tx, `UPDATE kernels SET agent_id = @a WHERE id = @id`, pgx.NamedArgs{"a": agentA(), "id": running})
	})
	got, err := s.KernelTargets(t.Context(), []entity.KernelID{kernelID(ending), kernelID(earlier), kernelID(running)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{ending.String(): true, earlier.String(): false, running.String(): false}
	if len(got) != 3 {
		t.Fatalf("targets = %+v, want 3", got)
	}
	for _, tg := range got {
		if tg.NoAgent != (tg.Name != running.String()) {
			t.Errorf("target %s NoAgent = %v, want true only for a kernel with no agent", tg.Name, tg.NoAgent)
		}
		if tg.DeleteGroup != want[tg.Name] {
			t.Errorf("target %s DeleteGroup = %v, want %v", tg.Name, tg.DeleteGroup, want[tg.Name])
		}
	}
}

func kernelEndTransition(t *testing.T) session.KernelTransition {
	t.Helper()
	for _, tr := range session.KernelTransitions() {
		if tr.Phase == session.PhaseKernelEnd {
			return tr
		}
	}
	t.Fatal("no kernel end transition")
	return session.KernelTransition{}
}

// A kernel that was moved to terminating and observed terminated before the request of its
// termination reached the runtime stays a candidate after the transition that ends it, and its
// release deletes the PodGroup when every kernel of the session ended that way. A kernel whose
// termination request succeeded is recorded released with the answer and is not a candidate.
func TestAKernelThatEndedBeforeItsTerminationRequestIsReleasedWithTheGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	_, early := e.AddSession(e.GroupA, "early")
	_, requested := e.AddSession(e.GroupA, "requested")
	endSessionOf(e, "terminating", early, requested)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = 'terminating' WHERE id = ANY(@ids)`, pgx.NamedArgs{"ids": []uuid.UUID{early, requested}})
	})
	e.Observe(early, "terminated", `{}`)
	e.Observe(requested, "terminated", `{}`)
	out, err := s.ApplyKernel(workerCtx(t), kernelEndTransition(t), []entity.KernelID{kernelID(early), kernelID(requested)})
	if err != nil || len(out.Moved) != 2 {
		t.Fatalf("apply = %v, %v, want both kernels moved", out.Moved, err)
	}
	if got := releaseSet(t, s); len(got) != 2 {
		t.Fatalf("candidates = %v, want both: the end of a kernel records no release", got)
	}
	answers := session.Answers{
		Phase: session.PhaseTerminateKernels, State: session.StateTerminating,
		List: []session.Answer{{KernelRef: session.KernelRef{Kernel: kernelID(requested)}}},
	}
	if _, err := s.RecordAnswers(workerCtx(t), answers); err != nil {
		t.Fatal(err)
	}
	got := releaseSet(t, s)
	if len(got) != 1 || !got[kernelID(early)] {
		t.Fatalf("candidates = %v, want only the kernel whose termination was not requested", got)
	}
	targets, err := s.KernelTargets(t.Context(), []entity.KernelID{kernelID(early)})
	if err != nil || len(targets) != 1 || !targets[0].DeleteGroup {
		t.Fatalf("targets = %+v, %v, want the PodGroup deleted with the release", targets, err)
	}
}
