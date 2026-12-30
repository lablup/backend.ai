package workersession_test

import (
	"cmp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// creatingWithLocal makes a session in creating whose kernel is on an agent and that mounts a
// `.local` vfolder of its project, and returns the session and the vfolder.
func creatingWithLocal(t *testing.T, e *sessiontest.Env, name string) (id, vfolder uuid.UUID) {
	t.Helper()
	id, kernel := e.AddSession(e.GroupA, name)
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	return id, e.AddLocalMount(id)
}

func createKernelCandidates(t *testing.T, e *sessiontest.Env) []entity.SessionID {
	t.Helper()
	got, err := newStore(t, e).ActionCandidates(t.Context(), session.ActionScan{
		Scan:  session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10},
		Phase: session.PhaseCreateKernels, State: session.StateCreating,
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A session that mounts the `.local` vfolder of its project is requested only once the user
// directory of its user in it is ready.
func TestCreateKernelsWaitsForTheUserDirectoryOfTheLocalVFolder(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, vfolder := creatingWithLocal(t, e, "local")
	other, otherKernel := e.AddSession(e.GroupA, "no mount")
	waiting(t, e, stay{session: other, kernel: otherKernel, state: "creating", age: time.Second})

	if got := createKernelCandidates(t, e); len(got) != 1 || got[0] != sid(other) {
		t.Fatalf("with no row: candidates = %v, want only the session with no mount", got)
	}
	e.AddUserDirectory(vfolder, "creating", "", "")
	if got := createKernelCandidates(t, e); len(got) != 1 || got[0] != sid(other) {
		t.Fatalf("creating: candidates = %v, want only the session with no mount", got)
	}
	e.SetUserDirectoryState(vfolder, "failed")
	if got := createKernelCandidates(t, e); len(got) != 1 || got[0] != sid(other) {
		t.Fatalf("failed: candidates = %v, want only the session with no mount", got)
	}
	e.SetUserDirectoryState(vfolder, "ready")
	got := createKernelCandidates(t, e)
	if len(got) != 2 || (got[0] != sid(id) && got[1] != sid(id)) {
		t.Fatalf("ready: candidates = %v, want both sessions", got)
	}
}

// A mount of a vfolder with another name is not a mount of the `.local` of the project.
func TestCreateKernelsDoesNotWaitForAVFolderThatIsNotLocal(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, vfolder := creatingWithLocal(t, e, "renamed")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE vfolders SET name = 'data' WHERE id = @p1`, pgx.NamedArgs{"p1": vfolder})
	})
	if got := createKernelCandidates(t, e); len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("candidates = %v, want the session", got)
	}
}

// A failed user directory of the user is a condition of the transition fail: the session moves
// to terminating with the code and the message of the report of the Storage Proxy.
func TestAFailedUserDirectoryFailsTheSessionWithTheReport(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, vfolder := creatingWithLocal(t, e, "doomed")
	e.AddUserDirectory(vfolder, "creating", "running", `{}`)
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	scan := session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10}
	if got, err := s.Candidates(t.Context(), tr, scan); err != nil || len(got) != 0 {
		t.Fatalf("creating: candidates = %v, %v, want none", got, err)
	}

	e.SetUserDirectoryState(vfolder, "failed")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE runtime_objects SET observed_state = 'failed', observed = '{"code": "owner_mismatch", "message": "the directory belongs to uid 5"}'
			WHERE external_kind = 'storage_operation'`, nil)
	})
	got, err := s.Candidates(t.Context(), tr, scan)
	if err != nil || len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("failed: candidates = %v, %v, want the session", got, err)
	}
	out, err := s.Apply(workerCtx(t), tr, got, 0)
	if err != nil || len(out.Moved) != 1 || e.State(id) != "terminating" {
		t.Fatalf("apply = %v, %v, state %s, want the session terminating", out.Moved, err, e.State(id))
	}
	code, message := failureOf(t, e, id)
	if code != "owner_mismatch" || !strings.Contains(message, vfolder.String()) || !strings.Contains(message, "the directory belongs to uid 5") {
		t.Errorf("failure = %s %q, want the code and the message of the report with the vfolder", code, message)
	}
}

// A failed row with no report still fails the session, with its own code.
func TestAFailedUserDirectoryWithNoReportFailsTheSessionWithADefaultCode(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, vfolder := creatingWithLocal(t, e, "no report")
	e.AddUserDirectory(vfolder, "failed", "", "")
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	if out, err := s.Apply(workerCtx(t), tr, []entity.SessionID{sid(id)}, 0); err != nil || len(out.Moved) != 1 {
		t.Fatalf("apply = %v, %v, want the session moved", out.Moved, err)
	}
	if code, _ := failureOf(t, e, id); code != "user_directory_failed" {
		t.Errorf("code = %s, want user_directory_failed", code)
	}
}

// The user directory of another user does not fail the session.
func TestAFailedUserDirectoryOfAnotherUserDoesNotFailTheSession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	_, vfolder := creatingWithLocal(t, e, "mine")
	other := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO vfolder_user_directories (vfolder_id, user_id, state) VALUES (@p1, @p2, 'failed')`, pgx.NamedArgs{"p1": vfolder, "p2": other})
	})
	got, err := newStore(t, e).Candidates(t.Context(), failTransition(t, session.StateCreating), session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
	if err != nil || len(got) != 0 {
		t.Fatalf("candidates = %v, %v, want none", got, err)
	}
}

// A session that waits past the timeout for a creating user directory fails with start_timeout,
// and the history row names the user directory it waited for.
func TestAStartTimeoutNamesTheUserDirectoryTheSessionWaitsFor(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "waits")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Hour})
	vfolder := e.AddLocalMount(id)
	e.AddUserDirectory(vfolder, "creating", "", "")
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute})
	if err != nil || len(got) != 1 {
		t.Fatalf("candidates = %v, %v, want the session", got, err)
	}
	if out, err := s.Apply(workerCtx(t), tr, got, time.Minute); err != nil || len(out.Moved) != 1 {
		t.Fatalf("apply = %v, %v", out.Moved, err)
	}
	code, message := failureOf(t, e, id)
	if code != "start_timeout" || !strings.Contains(message, "waiting_for_user_directory") || !strings.Contains(message, vfolder.String()) {
		t.Errorf("failure = %s %q, want start_timeout naming the user directory", code, message)
	}
}

// The mount of the `.local` vfolder of a project that is not personal is a user directory mount,
// and every other mount is one of the root.
func TestKernelRequestsMarkTheUserDirectoryMounts(t *testing.T) {
	for name, tc := range map[string]struct {
		change string
		want   session.MountKind
	}{
		"local of a project":          {want: session.MountUserDirectory},
		"local of a personal project": {change: `UPDATE projects SET type = 'personal'`, want: session.MountVFolder},
		"another vfolder":             {change: `UPDATE vfolders SET name = 'data'`, want: session.MountVFolder},
	} {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			id, _ := creatingWithLocal(t, e, "kind")
			if tc.change != "" {
				e.Tx(func(tx pgx.Tx) { e.Exec(tx, tc.change, pgx.NamedArgs{}) })
			}
			got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
			if err != nil || len(got) != 1 || len(got[0].Mounts) != 1 || got[0].Mounts[0].Kind != tc.want {
				t.Fatalf("requests = %+v, %v, want one mount of the kind %s", got, err, tc.want)
			}
		})
	}
}

// A kernel that ended because a user directory did not match sets the row of the directory back
// to creating; one that ended for another mount, or for another reason, leaves it.
func TestKernelTerminatedRemakesTheUserDirectory(t *testing.T) {
	for name, tc := range map[string]struct {
		row    string // the state of the row before, ready when empty
		reason string
		want   string
	}{
		"being made already":    {row: "creating", reason: "Error: mount-mismatch user-directory /x: mode", want: "creating"},
		"user directory":        {reason: "Error: mount-mismatch user-directory /home/work/.local: it is owned by uid 0, not 1000", want: "creating"},
		"with no reason word":   {reason: "mount-mismatch user-directory /x: it is not a directory", want: "creating"},
		"vfolder":               {reason: "Error: mount-mismatch vfolder /home/work/data: its mode is wrong", want: "ready"},
		"the words in the text": {reason: "Error: mount-mismatch vfolder /x mount-mismatch user-directory : mode", want: "ready"},
		"another end":           {reason: "Error: the command failed", want: "ready"},
	} {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			id, vfolder := creatingWithLocal(t, e, "local")
			e.AddUserDirectory(vfolder, cmp.Or(tc.row, "ready"), "succeeded", `{}`)
			e.Tx(func(tx pgx.Tx) {
				e.Exec(tx, `INSERT INTO storage_proxy_attempts (runtime_object_id, attempt, expires_at, dead, unconfirmed, failures)
				SELECT id, 1, now() + interval '1 hour', false, false, 0 FROM runtime_objects WHERE external_kind = 'storage_operation'`, pgx.NamedArgs{})
				e.Exec(tx, `UPDATE kernels SET state = 'terminated', terminated_at = now() WHERE session_id = @p1`, pgx.NamedArgs{"p1": id})
				e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
				SELECT 'kernel', id::text, 'kernel', id, 'terminated', now(), jsonb_build_object('wait_reason', @p2::text)
				FROM kernels WHERE session_id = @p1`, pgx.NamedArgs{"p1": id, "p2": tc.reason})
			})

			trans := transitionOf(t, session.PhaseKernelTerminated, session.StateCreating)
			if _, err := newStore(t, e).Apply(workerCtx(t), trans, []entity.SessionID{sid(id)}, 0); err != nil {
				t.Fatal(err)
			}

			var state string
			var forgotten, dead bool
			err := e.Pool.QueryRow(t.Context(), `SELECT d.state, o.observed_state IS NULL, a.dead FROM vfolder_user_directories d
				JOIN runtime_objects o ON o.external_kind = 'storage_operation'
				JOIN storage_proxy_attempts a ON a.runtime_object_id = o.id`).Scan(&state, &forgotten, &dead)
			if err != nil {
				t.Fatal(err)
			}
			remade := tc.want == "creating" && tc.row == ""
			if state != tc.want || forgotten != remade || dead != remade {
				t.Errorf("state = %s, observation forgotten = %v, attempt dead = %v, want %s and %v", state, forgotten, dead, tc.want, remade)
			}
		})
	}
}
