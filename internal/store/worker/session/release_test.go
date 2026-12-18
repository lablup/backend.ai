package workersession_test

import (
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

// end makes the kernel terminated by a move from the state, as the history records it.
func end(e *sessiontest.Env, kernel uuid.UUID, from string) {
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = 'terminated', terminated_at = now() WHERE id = @id`, pgx.NamedArgs{"id": kernel})
		e.Exec(tx, `INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, result)
			VALUES ('kernel', @id, 'state', @from, 'terminated', 'worker', 'success')`, pgx.NamedArgs{"id": kernel, "from": from})
	})
}

// A kernel that ended on its own in a session that ends, whose runtime object is terminated and
// not released, is a candidate of the release; marking it released takes it out and keeps what
// the observation held. A kernel that ended by a termination, a released one, one of a session
// that still runs, and one with no runtime object never are.
func TestReleaseCandidatesAreTheKernelsThatEndedOnTheirOwnAndMayStillHoldObjects(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	_, ended := e.AddSession(e.GroupA, "ended")
	_, byTermination := e.AddSession(e.GroupA, "by-termination")
	_, released := e.AddSession(e.GroupA, "released")
	_, running := e.AddSession(e.GroupA, "running")
	_, unreported := e.AddSession(e.GroupA, "unreported")
	_, stale := e.AddSession(e.GroupA, "stale")
	for _, k := range []struct {
		id   uuid.UUID
		from string
	}{{ended, "running"}, {byTermination, "terminating"}, {released, "running"}, {running, "running"}, {unreported, "running"}, {stale, "creating"}} {
		end(e, k.id, k.from)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = 'terminating' WHERE id IN (SELECT session_id FROM kernels WHERE id = ANY(@ids))`,
			pgx.NamedArgs{"ids": []uuid.UUID{ended, byTermination, released, unreported}})
		e.Exec(tx, `UPDATE kernels SET is_current = false WHERE id = @id`, pgx.NamedArgs{"id": stale})
	})
	e.Observe(ended, "terminated", `{"exit_code": 3}`)
	e.Observe(byTermination, "terminated", `{}`)
	e.Observe(released, "terminated", `{"released": true}`)
	e.Observe(running, "terminated", `{}`)
	e.Observe(stale, "terminated", `{}`)

	got, err := s.ReleaseCandidates(t.Context(), releaseScan())
	if err != nil {
		t.Fatal(err)
	}
	want := map[entity.KernelID]bool{kernelID(ended): true, kernelID(stale): true}
	if len(got) != len(want) {
		t.Fatalf("candidates = %v, want the kernel that ended on its own and the stale one", got)
	}
	for _, id := range got {
		if !want[id] {
			t.Fatalf("candidates = %v, want only %v", got, want)
		}
	}
	if err := s.MarkReleased(t.Context(), []entity.KernelID{kernelID(ended), kernelID(stale)}); err != nil {
		t.Fatal(err)
	}
	got, err = s.ReleaseCandidates(t.Context(), releaseScan())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("candidates after the mark = %v, want none", got)
	}
	var code int32
	var rel bool
	if err := e.Pool.QueryRow(t.Context(), `SELECT (observed ->> 'exit_code')::int, (observed ->> 'released')::bool FROM runtime_objects WHERE external_id = $1`, ended.String()).Scan(&code, &rel); err != nil || code != 3 || !rel {
		t.Fatalf("observation = exit %d released %v, %v, want exit code 3 kept and released", code, rel, err)
	}
	if got := e.ObservedState(ended); got != "terminated" {
		t.Fatalf("observed state = %q, want terminated", got)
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
	got, err := s.KernelTargets(t.Context(), []entity.KernelID{kernelID(ending), kernelID(earlier), kernelID(running)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{ending.String(): true, earlier.String(): false, running.String(): false}
	if len(got) != 3 {
		t.Fatalf("targets = %+v, want 3", got)
	}
	for _, tg := range got {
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

// A kernel that ends by a termination request is marked released in the transition, so the
// partial index of the unreleased kernel objects drops it. A kernel that ended on its own with no
// report of a release, among them one the runtime reported absent, stays a candidate and is
// released with the PodGroup once its session ends.
func TestAKernelEndedByARequestIsReleasedAndOneThatEndedAbsentIsReleasedWithTheGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	_, requested := e.AddSession(e.GroupA, "requested")
	_, absent := e.AddSession(e.GroupA, "absent")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = 'terminating' WHERE id = @id`, pgx.NamedArgs{"id": requested})
	})
	e.Observe(requested, "terminated", `{"exit_code": 0}`)
	out, err := s.ApplyKernel(workerCtx(t), kernelEndTransition(t), []entity.KernelID{kernelID(requested)})
	if err != nil || len(out.Moved) != 1 {
		t.Fatalf("apply = %v, %v, want the kernel moved", out.Moved, err)
	}
	var rel bool
	if err := e.Pool.QueryRow(t.Context(), `SELECT COALESCE((observed ->> 'released')::bool, false) FROM runtime_objects WHERE external_id = $1`, requested.String()).Scan(&rel); err != nil || !rel {
		t.Fatalf("released = %v, %v, want the kernel marked released by its end", rel, err)
	}

	end(e, absent, "running")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = 'terminating' WHERE id IN (SELECT session_id FROM kernels WHERE id = @id)`, pgx.NamedArgs{"id": absent})
	})
	e.Observe(absent, "terminated", `{}`)
	got, err := s.ReleaseCandidates(t.Context(), releaseScan())
	if err != nil || len(got) != 1 || got[0] != kernelID(absent) {
		t.Fatalf("candidates = %v, %v, want only the kernel that ended absent", got, err)
	}
	targets, err := s.KernelTargets(t.Context(), got)
	if err != nil || len(targets) != 1 || !targets[0].DeleteGroup {
		t.Fatalf("targets = %+v, %v, want the PodGroup deleted with the release", targets, err)
	}
}
