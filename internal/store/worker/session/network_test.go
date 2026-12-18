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

// join gives the session a network of its project in the state, and the session owns it when
// owned is true.
func join(t *testing.T, e *sessiontest.Env, id uuid.UUID, state string) uuid.UUID {
	t.Helper()
	return joinAs(t, e, netOf{id: id, state: state})
}

// own is join for the session that owns the network.
func own(t *testing.T, e *sessiontest.Env, id uuid.UUID, state string) uuid.UUID {
	t.Helper()
	return joinAs(t, e, netOf{id: id, state: state, owned: true})
}

// netOf is the network joinAs gives a session.
type netOf struct {
	id    uuid.UUID
	state string
	owned bool
}

func joinAs(t *testing.T, e *sessiontest.Env, n netOf) uuid.UUID {
	id, state, owned := n.id, n.state, n.owned
	t.Helper()
	var network uuid.UUID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO networks (name, driver, project_id, state, state_changed_at)
		VALUES ('n', 'kubernetes', $1, $2, now()) RETURNING id`, e.Project, state).Scan(&network); err != nil {
		t.Fatal(err)
	}
	kind := "persistent"
	if owned {
		kind = "volatile"
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET network_id = @n, network_type = @t WHERE id = @id`, pgx.NamedArgs{"n": network, "t": kind, "id": id})
		if owned {
			e.Exec(tx, `UPDATE networks SET owner_session_id = @id WHERE id = @n`, pgx.NamedArgs{"n": network, "id": id})
		}
	})
	return network
}

func desiredOfNetwork(t *testing.T, e *sessiontest.Env, id uuid.UUID) string {
	t.Helper()
	var d *string
	if err := e.Pool.QueryRow(t.Context(), `SELECT desired_state FROM networks WHERE id = $1`, id).Scan(&d); err != nil {
		t.Fatal(err)
	}
	if d == nil {
		return ""
	}
	return *d
}

func cancelTransition(t *testing.T) session.Transition {
	t.Helper()
	for _, tr := range session.Transitions() {
		if tr.Phase == session.PhaseCancel && tr.From == session.StatePending {
			return tr
		}
	}
	t.Fatal("no cancel transition from pending")
	return session.Transition{}
}

// A session that ends requests the purge of the network it owns, and one that ends with a
// network of its project leaves it.
func TestAnEndedSessionRequestsThePurgeOfItsOwnNetworkOnly(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	owner, _ := e.AddSession(e.GroupA, "owner")
	member, _ := e.AddSession(e.GroupA, "member")
	owned := own(t, e, owner, "ready")
	shared := join(t, e, member, "ready")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET desired_state = 'terminated' WHERE id = ANY(@ids)`, pgx.NamedArgs{"ids": []uuid.UUID{owner, member}})
	})

	out, err := s.Apply(workerCtx(t), cancelTransition(t), []entity.SessionID{sid(owner), sid(member)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 2 {
		t.Fatalf("moved %v, want both sessions cancelled", out.Moved)
	}
	if got := desiredOfNetwork(t, e, owned); got != "purged" {
		t.Errorf("desired state of the network of the session = %q, want purged", got)
	}
	if got := desiredOfNetwork(t, e, shared); got != "" {
		t.Errorf("desired state of the network of the project = %q, want none", got)
	}
}

// The kernels of a creating session are requested once the network it owns is ready, not
// before.
func TestCreateKernelsWaitsForTheNetworkTheSessionOwns(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "cluster")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	network := own(t, e, id, "creating")
	for _, state := range []string{"creating", "failed"} {
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE networks SET state = @s WHERE id = @id`, pgx.NamedArgs{"s": state, "id": network})
		})
		if got := createKernelCandidates(t, e); len(got) != 0 {
			t.Fatalf("network %s: candidates = %v, want none", state, got)
		}
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE networks SET state = 'ready' WHERE id = @id`, pgx.NamedArgs{"id": network})
	})
	if got := createKernelCandidates(t, e); len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("network ready: candidates = %v, want the session", got)
	}
}

// A failed network the session owns is a condition of the transition fail, with its own code.
func TestAFailedOwnNetworkFailsTheSession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "cluster")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	network := own(t, e, id, "creating")
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	scan := session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10}
	if got, err := s.Candidates(t.Context(), tr, scan); err != nil || len(got) != 0 {
		t.Fatalf("creating: candidates = %v, %v, want none", got, err)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE networks SET state = 'failed' WHERE id = @id`, pgx.NamedArgs{"id": network})
	})
	got, err := s.Candidates(t.Context(), tr, scan)
	if err != nil || len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("failed: candidates = %v, %v, want the session", got, err)
	}
	if out, err := s.Apply(workerCtx(t), tr, got, 0); err != nil || len(out.Moved) != 1 || e.State(id) != "terminating" {
		t.Fatalf("apply = %v, %v, state %s, want the session terminating", out.Moved, err, e.State(id))
	}
	if code, _ := failureOf(t, e, id); code != "network_failed" {
		t.Errorf("code = %s, want network_failed", code)
	}
}
