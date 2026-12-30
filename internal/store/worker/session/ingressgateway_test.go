package workersession_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// app is an app of a session to publish, registered outside when written is true.
type app struct {
	session uuid.UUID
	name    string
	written bool
}

// publish gives the app a frontend that holds a name and port 443.
func publish(t *testing.T, e *sessiontest.Env, a app) uuid.UUID {
	t.Helper()
	backend, frontend, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	args := pgx.NamedArgs{"b": backend, "f": frontend, "g": group, "s": a.session, "a": a.name, "n": "app-" + frontend.String()[24:]}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', @s) RETURNING id, entity_type, entity_id)
			INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id) SELECT @b::uuid, entity_type, entity_id, @a::text, id FROM i`, args)
		e.Exec(tx, `INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port) VALUES (@f, (SELECT ingress_id FROM ingress_backends WHERE id = @b), @g, @n, 443)`, args)
		e.Exec(tx, `INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) VALUES (@g, @n, @f)`, args)
		e.Exec(tx, `INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) VALUES (@g, 443, @f)`, args)
		if a.written {
			e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
				VALUES ('httproute', @f::uuid::text, 'ingress_frontend', @f)`, args)
		}
	})
	return frontend
}

// published is the state of the frontend, and empty when it is gone.
func published(t *testing.T, e *sessiontest.Env, frontend uuid.UUID) string {
	t.Helper()
	var state string
	if err := e.Pool.QueryRow(t.Context(), `SELECT COALESCE((SELECT state FROM ingress_frontends WHERE id = $1), '')`, frontend).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func transition(t *testing.T, phase string, from session.State, desired session.DesiredState) session.Transition {
	t.Helper()
	for _, tr := range session.Transitions() {
		if tr.Phase == phase && tr.From == from && tr.Desired == desired {
			return tr
		}
	}
	t.Fatalf("no %s transition from %s", phase, from)
	return session.Transition{}
}

// The end of a session deletes its unwritten frontends and releases its written ones; a stop
// keeps both.
func TestTheEndOfASessionReleasesItsFrontends(t *testing.T) {
	cases := map[string]struct {
		phase          string
		from           session.State
		desired        session.DesiredState
		forced         bool
		unwritten, out string
	}{
		"cancel":             {phase: session.PhaseCancel, from: session.StatePending, desired: session.DesiredTerminated, out: "releasing"},
		"force terminate":    {phase: session.PhaseForceTerminate, from: session.StateRunning, desired: session.DesiredTerminated, forced: true, out: "releasing"},
		"terminate":          {phase: session.PhaseTerminate, from: session.StateTerminating, desired: session.DesiredTerminated, out: "releasing"},
		"terminate stopped":  {phase: session.PhaseTerminateStopped, from: session.StateStopped, desired: session.DesiredTerminated, out: "releasing"},
		"stop":               {phase: session.PhaseStop, from: session.StatePending, desired: session.DesiredStopped, unwritten: "pending", out: "pending"},
		"end of the stopped": {phase: session.PhaseStopped, from: session.StateStopping, desired: session.DesiredStopped, unwritten: "pending", out: "pending"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			s := newStore(t, e)
			id, kernel := e.AddSession(e.GroupA, "s")
			unwritten, written := publish(t, e, app{session: id, name: "jupyter"}), publish(t, e, app{session: id, name: "ttyd", written: true})
			args := pgx.NamedArgs{"id": id, "k": kernel, "from": c.from, "d": c.desired, "forced": c.forced}
			e.Tx(func(tx pgx.Tx) {
				e.Exec(tx, `UPDATE sessions SET state = @from, desired_state = @d,
					force_requested_at = CASE WHEN @forced::bool THEN now() END WHERE id = @id`, args)
				if c.from != session.StatePending {
					e.Exec(tx, `UPDATE kernels SET state = 'terminated', terminated_at = now() WHERE id = @k`, args)
				}
			})
			out, err := s.Apply(workerCtx(t), transition(t, c.phase, c.from, c.desired), []entity.SessionID{sid(id)}, 0)
			if err != nil || len(out.Moved) != 1 {
				t.Fatalf("apply = %v moved %v", err, out.Moved)
			}
			if got := published(t, e, unwritten); got != c.unwritten {
				t.Errorf("unwritten frontend = %q, want %q", got, c.unwritten)
			}
			if got := published(t, e, written); got != c.out {
				t.Errorf("written frontend = %q, want %q", got, c.out)
			}
		})
	}
}

// Two ends of one session apply once.
func TestConcurrentEndsOfASession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	s := newStore(t, e)
	id, _ := e.AddSession(e.GroupA, "s")
	unwritten, written := publish(t, e, app{session: id, name: "jupyter"}), publish(t, e, app{session: id, name: "ttyd", written: true})
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET desired_state = 'terminated' WHERE id = @id`, pgx.NamedArgs{"id": id})
	})
	cancel := cancelTransition(t)
	type result struct {
		moved int
		err   error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			out, err := s.Apply(workerCtx(t), cancel, []entity.SessionID{sid(id)}, 0)
			results <- result{len(out.Moved), err}
		}()
	}
	moved := 0
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		moved += r.moved
	}
	if moved != 1 || published(t, e, unwritten) != "" || published(t, e, written) != "releasing" {
		t.Fatalf("moved %d, frontends %q and %q", moved, published(t, e, unwritten), published(t, e, written))
	}
}
