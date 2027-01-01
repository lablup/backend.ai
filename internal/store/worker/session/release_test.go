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
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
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

// addSibling adds a kernel of the same run as the main kernel: created with it.
func addSibling(e *sessiontest.Env, main uuid.UUID, state string) uuid.UUID {
	sibling := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, created_at, updated_at)
			SELECT @sibling, session_id, kernel_group_id, 2, 1, 'main2', @state, now(), created_at, now() FROM kernels WHERE id = @main`,
			pgx.NamedArgs{"sibling": sibling, "main": main, "state": state})
	})
	return sibling
}

// The main kernel of a run is a candidate only once every other kernel of the run ended and its
// release is recorded, and its target names the run. The kernels of another run do not hold it, and
// a stopped session releases its kernels too.
func TestTheMainKernelIsReleasedAfterTheOtherKernelsOfItsRun(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	id, main := e.AddSession(e.GroupA, "run")
	sibling := addSibling(e, main, "running")
	end(e, main)
	endSessionOf(e, "stopped", main)
	if got := releaseSet(t, s); len(got) != 0 {
		t.Fatalf("candidates while a kernel of the run runs = %v, want none", got)
	}
	end(e, sibling)
	if got := releaseSet(t, s); len(got) != 1 || !got[kernelID(sibling)] {
		t.Fatalf("candidates = %v, want the other kernel of the run", got)
	}
	if err := s.MarkReleased(t.Context(), []entity.KernelID{kernelID(sibling)}); err != nil {
		t.Fatal(err)
	}
	// A kernel of the next run, with another creation time.
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET is_current = false WHERE id = ANY(@ids)`, pgx.NamedArgs{"ids": []uuid.UUID{main, sibling}})
		e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, created_at, updated_at)
			SELECT @next, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, 'running', now(), created_at + interval '1 second', now()
			FROM kernels WHERE id = @main`, pgx.NamedArgs{"next": uuid.Must(uuid.NewV7()), "main": main})
	})
	// A worker that restarted reads the same from the database.
	s = newStore(t, e)
	if got := releaseSet(t, s); len(got) != 1 || !got[kernelID(main)] {
		t.Fatalf("candidates = %v, want the main kernel", got)
	}
	targets, err := s.KernelTargets(t.Context(), []entity.KernelID{kernelID(main), kernelID(sibling)})
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets = %+v, %v, want 2", targets, err)
	}
	want := entity.SessionRun{Session: sid(id), MainKernel: kernelID(main)}
	for _, tg := range targets {
		if tg.Name == main.String() {
			if tg.Run == nil || *tg.Run != want {
				t.Errorf("run of the main kernel = %+v, want %+v", tg.Run, want)
			}
		} else if tg.Run != nil {
			t.Errorf("run of another kernel = %+v, want none", tg.Run)
		}
		if !tg.NoAgent {
			t.Errorf("target %s NoAgent = false, want true for a kernel with no agent", tg.Name)
		}
	}
}

func kernelTransition(t *testing.T, phase string, from session.KernelState) session.KernelTransition {
	t.Helper()
	for _, tr := range session.KernelTransitions() {
		if tr.Phase == phase && tr.From == from {
			return tr
		}
	}
	t.Fatalf("no kernel transition %s from %s", phase, from)
	return session.KernelTransition{}
}

// A kernel that was moved to terminating and observed terminated before the request of its
// termination reached the runtime stays a candidate after the transition that ends it. A kernel
// whose termination request succeeded is recorded released with the answer, except the main kernel
// of a run, which is released with the run.
func TestAKernelThatEndedBeforeItsTerminationRequestIsReleased(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	_, early := e.AddSession(e.GroupA, "early")
	_, main := e.AddSession(e.GroupA, "requested")
	requested := addSibling(e, main, "terminating")
	endSessionOf(e, "terminating", early, main)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = 'terminating' WHERE id = ANY(@ids)`, pgx.NamedArgs{"ids": []uuid.UUID{early, main}})
	})
	ids := []entity.KernelID{kernelID(early), kernelID(main), kernelID(requested)}
	for _, k := range []uuid.UUID{early, main, requested} {
		e.Observe(k, "terminated", `{}`)
	}
	out, err := s.ApplyKernel(workerCtx(t), kernelTransition(t, session.PhaseKernelEnd, session.KernelTerminating), ids)
	if err != nil || len(out.Moved) != 3 {
		t.Fatalf("apply = %v, %v, want the kernels moved", out.Moved, err)
	}
	if got := releaseSet(t, s); len(got) != 2 || !got[kernelID(early)] || !got[kernelID(requested)] {
		t.Fatalf("candidates = %v, want all but the main kernel of two: the end of a kernel records no release", got)
	}
	answers := session.Answers{
		Phase: session.PhaseTerminateKernels, State: session.StateTerminating,
		List: []session.Answer{
			{KernelRef: session.KernelRef{Kernel: kernelID(main)}},
			{KernelRef: session.KernelRef{Kernel: kernelID(requested)}},
		},
	}
	if _, err := s.RecordAnswers(workerCtx(t), answers); err != nil {
		t.Fatal(err)
	}
	got := releaseSet(t, s)
	if len(got) != 2 || !got[kernelID(early)] || !got[kernelID(main)] {
		t.Fatalf("candidates = %v, want the kernel with no request and the main kernel", got)
	}
}

// While a log data source is registered, a kernel that ended on its own is a candidate only once
// the release grace passed since it ended, counted from the stored time, so a worker that
// restarted waits only for the rest. A sibling that its end moved to terminating, observed
// terminated before its request, waits too. Without a log data source or with no grace it is a
// candidate at once, and so is a kernel whose termination was requested, forced or not.
func TestReleaseCandidatesWaitForTheGraceOfAKernelThatEndedOnItsOwn(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	ownSession, own := e.AddSession(e.GroupA, "own")
	sibling := uuid.Must(uuid.NewV7())
	askedSession, asked := e.AddSession(e.GroupA, "asked")
	forcedSession, forced := e.AddSession(e.GroupA, "forced")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
			SELECT @sibling, session_id, kernel_group_id, 2, 1, 'main2', 'running', now(), now() FROM kernels WHERE id = @own`,
			pgx.NamedArgs{"sibling": sibling, "own": own})
		e.Exec(tx, `UPDATE sessions SET state = 'running' WHERE id = @id`, pgx.NamedArgs{"id": ownSession})
		e.Exec(tx, `UPDATE sessions SET desired_state = 'terminated' WHERE id = @id`, pgx.NamedArgs{"id": askedSession})
		e.Exec(tx, `UPDATE kernels SET state = CASE WHEN id = @asked THEN 'terminating' ELSE 'running' END WHERE id = ANY(@ids)`,
			pgx.NamedArgs{"asked": asked, "ids": []uuid.UUID{own, asked, forced}})
		e.Exec(tx, `UPDATE sessions SET state = 'running', desired_state = 'terminated', force_requested_at = now() WHERE id = @id`,
			pgx.NamedArgs{"id": forcedSession})
	})
	s := newStore(t, e)
	waiting := newStoreWithGrace(t, e, time.Minute)

	e.Observe(own, "terminated", `{}`)
	e.Observe(asked, "terminated", `{}`)
	e.Observe(sibling, "terminated", `{}`)
	for _, k := range []struct {
		id    uuid.UUID
		phase string
		from  session.KernelState
	}{{own, session.PhaseSelfTerminate, session.KernelRunning}, {asked, session.PhaseKernelEnd, session.KernelTerminating}} {
		out, err := waiting.ApplyKernel(workerCtx(t), kernelTransition(t, k.phase, k.from), []entity.KernelID{kernelID(k.id)})
		if err != nil || len(out.Moved) != 1 {
			t.Fatalf("apply %s = %v, %v, want the kernel moved", k.phase, out.Moved, err)
		}
	}
	force := session.Transition{Phase: session.PhaseForceTerminate, From: session.StateRunning, Desired: session.DesiredTerminated, To: session.StateTerminated}
	out, err := waiting.Apply(workerCtx(t), force, []entity.SessionID{sid(forcedSession)}, 0)
	if err != nil || len(out.Moved) != 1 {
		t.Fatalf("force = %v, %v, want the session moved", out.Moved, err)
	}
	ended := session.Transition{Phase: session.PhaseKernelTerminated, From: session.StateRunning, Desired: session.DesiredRunning, To: session.StateTerminating}
	out, err = waiting.Apply(workerCtx(t), ended, []entity.SessionID{sid(ownSession)}, 0)
	if err != nil || len(out.Moved) != 1 {
		t.Fatalf("kernel terminated = %v, %v, want the session moved", out.Moved, err)
	}
	kernelOut, err := waiting.ApplyKernel(workerCtx(t), kernelTransition(t, session.PhaseKernelEnd, session.KernelTerminating), []entity.KernelID{kernelID(sibling)})
	if err != nil || len(kernelOut.Moved) != 1 {
		t.Fatalf("end the sibling = %v, %v, want the kernel moved", kernelOut.Moved, err)
	}
	endSessionOf(e, "terminating", asked)

	// Without a log data source nothing waits; a data source of another signal is no log one.
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO data_sources (name, signal, kind) VALUES ('metrics', 'metric', 'prometheus')`, nil)
	})
	if got := releaseSet(t, waiting); len(got) != 4 {
		t.Fatalf("candidates without a log data source = %v, want all four", got)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO data_sources (name, signal, kind) VALUES ('logs', 'log', 'loki')`, nil)
	})
	got := releaseSet(t, waiting)
	if len(got) != 2 || !got[kernelID(asked)] || !got[kernelID(forced)] {
		t.Fatalf("candidates within the grace = %v, want only the kernels whose termination was requested", got)
	}
	if got := releaseSet(t, s); len(got) != 4 {
		t.Fatalf("candidates with no grace = %v, want all four", got)
	}

	// A request of the termination ends the wait of the sibling, not of the kernel that ended on
	// its own before it.
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET desired_state = 'terminated' WHERE id = @id`, pgx.NamedArgs{"id": ownSession})
	})
	got = releaseSet(t, waiting)
	if len(got) != 3 || !got[kernelID(sibling)] || got[kernelID(own)] {
		t.Fatalf("candidates after the request = %v, want the sibling too", got)
	}

	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET terminated_at = now() - interval '61 seconds' WHERE id = @id`, pgx.NamedArgs{"id": own})
	})
	if got := releaseSet(t, newStoreWithGrace(t, e, time.Minute)); len(got) != 4 || !got[kernelID(own)] {
		t.Fatalf("candidates of a new store after the grace = %v, want all four", got)
	}
}

func newStoreWithGrace(t *testing.T, e *sessiontest.Env, grace time.Duration) *workersession.Store {
	t.Helper()
	wake, err := wakeup.New(e.Pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workersession.New(e.Pool, wake, secrets, workersession.Options{ReleaseGrace: grace})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The main group need not be the first one: its first kernel is the main kernel of the run,
// whatever its local rank.
func TestTheMainKernelBehindTheOtherGroupsHoldsTheRun(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	id, main := e.AddSession(e.GroupA, "behind")
	worker, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET local_rank = 1 WHERE id = @main`, pgx.NamedArgs{"main": main})
		e.Exec(tx, `INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture) VALUES (@group, @session, 'worker', 1, 'img', 'x86_64')`,
			pgx.NamedArgs{"group": group, "session": id})
		e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, created_at, updated_at)
			SELECT @worker, session_id, @group, 1, 0, 'worker1', 'running', now(), created_at, now() FROM kernels WHERE id = @main`,
			pgx.NamedArgs{"worker": worker, "group": group, "main": main})
	})
	end(e, main)
	endSessionOf(e, "terminated", main)
	if got := releaseSet(t, s); len(got) != 0 {
		t.Fatalf("candidates while a kernel of the run runs = %v, want none", got)
	}
	targets, err := s.KernelTargets(t.Context(), []entity.KernelID{kernelID(main), kernelID(worker)})
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets = %+v, %v, want 2", targets, err)
	}
	for _, tg := range targets {
		if (tg.Run != nil) != (tg.Name == main.String()) {
			t.Errorf("target %s has the run %+v, want the main kernel only to have it", tg.Name, tg.Run)
		}
	}
	end(e, worker)
	if err := s.MarkReleased(t.Context(), []entity.KernelID{kernelID(worker)}); err != nil {
		t.Fatal(err)
	}
	if got := releaseSet(t, s); len(got) != 1 || !got[kernelID(main)] {
		t.Fatalf("candidates = %v, want the main kernel", got)
	}
}
