package workersession_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// waitRow is the wait reason of a session.
type waitRow struct {
	Kind, Message, Scope string
	DependsOn            uuid.UUID
	UpdatedAt            time.Time
}

// waitReason returns the wait reason of the session, false when it has none.
func waitReason(t *testing.T, e *sessiontest.Env, id uuid.UUID) (waitRow, bool) {
	t.Helper()
	var r waitRow
	err := e.Pool.QueryRow(t.Context(), `SELECT kind, message, COALESCE(limit_scope, ''),
		COALESCE(depends_on, '00000000-0000-0000-0000-000000000000'), updated_at
		FROM session_wait_reasons WHERE session_id = $1`, id).Scan(&r.Kind, &r.Message, &r.Scope, &r.DependsOn, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return waitRow{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return r, true
}

// wantWait fails unless the session waits for the kind.
func wantWait(t *testing.T, e *sessiontest.Env, id uuid.UUID, kind session.WaitKind) waitRow {
	t.Helper()
	r, ok := waitReason(t, e, id)
	if !ok || r.Kind != string(kind) {
		t.Fatalf("wait reason = %+v (found %v), want the kind %s", r, ok, kind)
	}
	return r
}

// startsLater makes the session ask to start in a day.
func startsLater(e *sessiontest.Env, id uuid.UUID) {
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET requested_starts_at = now() + interval '1 day' WHERE id = @p1`, pgx.NamedArgs{"p1": id})
	})
}

// limitUserCPU gives the user a policy that limits the total of cpu.
func limitUserCPU(e *sessiontest.Env, limit int) {
	e.T.Helper()
	policy := e.Policy(100)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES (@p1, @p2, 'total', @p3)`,
			pgx.NamedArgs{"p1": policy, "p2": e.Slot, "p3": limit})
	})
	e.SetUserPolicy(policy)
}

func TestTheWaitReasonNamesTheDependencyThatIsRunning(t *testing.T) {
	e := dependent(t)
	candidates(t, newStore(t, e.Env))
	r := wantWait(t, e.Env, e.session, session.WaitDependency)
	if r.DependsOn != e.dependency || !strings.Contains(r.Message, `"dependency"`) || !strings.Contains(r.Message, e.dependency.String()) {
		t.Errorf("wait reason = %+v, want the dependency named", r)
	}
}

func TestAFailedDependencyComesBeforeARunningOne(t *testing.T) {
	e := dependent(t)
	failed, _ := e.AddSession(e.GroupA, "failed dependency")
	dependOn(t, e.Env, e.session, failed)
	terminate(t, e.Env, failed, "failure")
	candidates(t, newStore(t, e.Env))
	if r := wantWait(t, e.Env, e.session, session.WaitDependencyFailed); r.DependsOn != failed {
		t.Errorf("depends_on = %s, want %s", r.DependsOn, failed)
	}
}

// A session with several reasons keeps the one checked first: the dependency, then the start time,
// then the limit of concurrent sessions.
func TestTheWaitReasonFollowsTheOrderOfTheChecks(t *testing.T) {
	e := dependent(t)
	e.LimitUser(e.GroupA, 1)
	both, _ := e.AddSession(e.GroupA, "later and at the limit")
	startsLater(e.Env, both)
	startsLater(e.Env, e.session)
	candidates(t, newStore(t, e.Env))
	wantWait(t, e.Env, e.session, session.WaitDependency)
	wantWait(t, e.Env, both, session.WaitStartTime)
}

func TestTheWaitReasonNamesTheLimitOfConcurrentSessions(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	candidates(t, newStore(t, e))
	r := wantWait(t, e, waiting, session.WaitSessionLimit)
	if r.Scope != "user" || !strings.Contains(r.Message, "1 concurrent sessions") {
		t.Errorf("wait reason = %+v, want the limit of the user", r)
	}
}

// The placement records the limit of concurrent sessions, and the next scan leaves the row as it
// is.
func TestThePlacementAndTheScanRecordTheSameSessionLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	a, _ := e.AddSession(e.GroupA, "a")
	b, _ := e.AddSession(e.GroupA, "b")
	s := newStore(t, e)
	schedule(t, s, a, b)
	placed := wantWait(t, e, b, session.WaitSessionLimit)
	candidates(t, s)
	if got := wantWait(t, e, b, session.WaitSessionLimit); got != placed {
		t.Errorf("wait reason after the scan = %+v, want %+v", got, placed)
	}
}

func TestTheWaitReasonNamesTheResourceLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	limitUserCPU(e, 1)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	s := newStore(t, e)
	schedule(t, s, waiting)
	r := wantWait(t, e, waiting, session.WaitResourceLimit)
	if want := (session.ResourceLimit{Scope: "user", Slot: "cpu", Quantity: "1"}).Message(); r.Scope != "user" || r.Message != want {
		t.Errorf("wait reason = %+v, want %q", r, want)
	}
	candidates(t, s)
	if got := wantWait(t, e, waiting, session.WaitResourceLimit); got != r {
		t.Errorf("wait reason after the scan = %+v, want %+v", got, r)
	}
}

func TestTheWaitReasonOfASessionNoAgentHasRoomFor(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 1)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	candidates(t, newStore(t, e))
	if r := wantWait(t, e, waiting, session.WaitNoAgent); r.Message != session.NoCapacityMessage {
		t.Errorf("message = %q, want %q", r.Message, session.NoCapacityMessage)
	}
}

func TestTheWaitReasonOfASessionNoGPUHasRoomFor(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	p.gpuAgent(agentID(1), gpuDevice{gib: 80})
	store := newStore(t, p.e)
	holder, _ := p.wholeSession("holder", 1, nil)
	if got := schedule(t, store, holder); !moved(got, holder) {
		t.Fatalf("outcome = %+v, want the holder placed", got)
	}
	waiting := p.waiting(1, nil)[0]
	page(t, store, 10)
	r := wantWait(t, p.e, waiting, session.WaitNoAgent)
	if r.Message != session.NoAgentMessage {
		t.Errorf("message = %q, want %q", r.Message, session.NoAgentMessage)
	}
	page(t, store, 10)
	if got := wantWait(t, p.e, waiting, session.WaitNoAgent); got != r {
		t.Errorf("wait reason after the next scan = %+v, want %+v", got, r)
	}
}

func TestTheWaitReasonIsWrittenOnlyWhenItChanges(t *testing.T) {
	e := dependent(t)
	s := newStore(t, e.Env)
	candidates(t, s)
	first := wantWait(t, e.Env, e.session, session.WaitDependency)
	candidates(t, s)
	if got := wantWait(t, e.Env, e.session, session.WaitDependency); !got.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("updated_at = %s, want %s", got.UpdatedAt, first.UpdatedAt)
	}
	terminate(t, e.Env, e.dependency, "failure")
	candidates(t, s)
	if got := wantWait(t, e.Env, e.session, session.WaitDependencyFailed); !got.UpdatedAt.After(first.UpdatedAt) {
		t.Errorf("updated_at = %s, want after %s", got.UpdatedAt, first.UpdatedAt)
	}
}

// A session that no longer waits for what the scan found loses the reason, and one that is placed
// has none.
func TestASessionThatStartsHasNoWaitReason(t *testing.T) {
	e := dependent(t)
	s := newStore(t, e.Env)
	candidates(t, s)
	wantWait(t, e.Env, e.session, session.WaitDependency)
	terminate(t, e.Env, e.dependency, "success")
	if got := candidates(t, s); !slices.Contains(got, sid(e.session)) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if r, ok := waitReason(t, e.Env, e.session); ok {
		t.Errorf("wait reason = %+v, want none", r)
	}
}

func TestThePlacementDeletesTheWaitReason(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 1)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	s := newStore(t, e)
	candidates(t, s)
	wantWait(t, e, waiting, session.WaitNoAgent)
	e.AddAgent(agentB(), e.GroupA, 16)
	if out := schedule(t, s, waiting); !moved(out, waiting) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
	if r, ok := waitReason(t, e, waiting); ok {
		t.Errorf("wait reason = %+v, want none", r)
	}
}

func TestACanceledSessionHasNoWaitReason(t *testing.T) {
	e := dependent(t)
	s := newStore(t, e.Env)
	candidates(t, s)
	wantWait(t, e.Env, e.session, session.WaitDependency)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET desired_state = 'terminated' WHERE id = @p1`, pgx.NamedArgs{"p1": e.session})
	})
	cancel := transitionOf(t, session.PhaseCancel, session.StatePending)
	if _, err := s.Apply(workerCtx(t), cancel, []entity.SessionID{sid(e.session)}, 0); err != nil {
		t.Fatal(err)
	}
	if r, ok := waitReason(t, e.Env, e.session); ok {
		t.Errorf("wait reason = %+v, want none", r)
	}
}

// A session another transaction moves to preparing gets no reason, and the scan does not wait for
// it.
func TestTheScanDoesNotWriteASessionThatIsStarting(t *testing.T) {
	e := dependent(t)
	s := newStore(t, e.Env)
	tx, err := e.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `UPDATE sessions SET state = 'preparing' WHERE id = $1`, e.session); err != nil {
		t.Fatal(err)
	}
	candidates(t, s)
	if r, ok := waitReason(t, e.Env, e.session); ok {
		t.Errorf("wait reason while the session is locked = %+v, want none", r)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	candidates(t, s)
	if r, ok := waitReason(t, e.Env, e.session); ok {
		t.Errorf("wait reason of a preparing session = %+v, want none", r)
	}
}

func TestTheLimitOfConcurrentSessionsComesBeforeNoAgent(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 1)
	e.LimitUser(e.GroupA, 1)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	candidates(t, newStore(t, e))
	wantWait(t, e, waiting, session.WaitSessionLimit)
}

func TestTheWaitReasonNamesEachLimitOfConcurrentSessions(t *testing.T) {
	for name, tc := range map[string]struct {
		limit    func(e *sessiontest.Env)
		scope    string
		perGroup bool
	}{
		"user":                      {limit: func(e *sessiontest.Env) { e.SetUserPolicy(e.Policy(1)) }, scope: "user"},
		"user in resource group":    {limit: func(e *sessiontest.Env) { e.LimitUser(e.GroupA, 1) }, scope: "user", perGroup: true},
		"project":                   {limit: func(e *sessiontest.Env) { e.SetupProject(uuid.NullUUID{}, sessiontest.Valid(e.Policy(1))) }, scope: "project"},
		"project in resource group": {limit: func(e *sessiontest.Env) { e.LimitProject(e.GroupA, 1) }, scope: "project", perGroup: true},
		"domain":                    {limit: func(e *sessiontest.Env) { e.SetupProject(sessiontest.Valid(e.Policy(1)), uuid.NullUUID{}) }, scope: "domain"},
		"domain in resource group":  {limit: func(e *sessiontest.Env) { e.LimitDomain(e.GroupA, 1) }, scope: "domain", perGroup: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			e.AddAgent(agentA(), e.GroupA, 16)
			tc.limit(e)
			running, _ := e.AddSession(e.GroupA, "running")
			holding(t, e, running)
			waiting, _ := e.AddSession(e.GroupA, "waiting")
			candidates(t, newStore(t, e))
			r := wantWait(t, e, waiting, session.WaitSessionLimit)
			if r.Scope != tc.scope || strings.Contains(r.Message, "for this resource group") != tc.perGroup {
				t.Errorf("wait reason = %+v, want the limit of the %s, per group %v", r, tc.scope, tc.perGroup)
			}
		})
	}
}

// The reason the scan wrote goes once an agent has room, and the one the placement wrote stays.
func TestTheScanDeletesOnlyTheNoAgentReasonItWrote(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 1)
	full, _ := e.AddSession(e.GroupA, "no capacity")
	s := newStore(t, e)
	candidates(t, s)
	wantWait(t, e, full, session.WaitNoAgent)
	e.AddAgent(agentB(), e.GroupA, 16)
	other, _ := e.AddSession(e.GroupA, "other architecture")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernel_groups SET architecture = 'aarch64' WHERE session_id = @p1`, pgx.NamedArgs{"p1": other})
	})
	schedule(t, s, other)
	placement := wantWait(t, e, other, session.WaitNoAgent)
	if placement.Message != session.NoAgentMessage {
		t.Fatalf("message = %q, want %q", placement.Message, session.NoAgentMessage)
	}
	candidates(t, s)
	if r, ok := waitReason(t, e, full); ok {
		t.Errorf("wait reason of the scan = %+v, want none", r)
	}
	if got := wantWait(t, e, other, session.WaitNoAgent); got != placement {
		t.Errorf("wait reason of the placement = %+v, want %+v", got, placement)
	}
}

// A reason that cannot be written does not undo the session the same batch placed.
func TestAFailedWaitReasonKeepsThePlacedSessions(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	a, _ := e.AddSession(e.GroupA, "a")
	b, _ := e.AddSession(e.GroupA, "b")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `ALTER TABLE session_wait_reasons ADD CONSTRAINT ck_test_no_row CHECK (false) NOT VALID`, nil)
	})
	if out := schedule(t, newStore(t, e), a, b); !moved(out, a) || len(out.Waiting) != 1 {
		t.Fatalf("outcome = %+v, want a placed and b waiting", out)
	}
	if got := e.State(a); got != "preparing" {
		t.Errorf("state = %s, want preparing", got)
	}
}

// limitAfterScan puts the user at the limit once, after the scan read the sessions to schedule.
type limitAfterScan struct {
	limit func()
}

func (l *limitAfterScan) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if l.limit != nil && strings.HasPrefix(q.SQL, "-- name: ScheduleKernels ") {
		l.limit()
		l.limit = nil
	}
	return ctx
}

func (*limitAfterScan) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A session the GPU scan finds no room for, which reached the limit of concurrent sessions after
// the scan read it, keeps the limit.
func TestTheLimitReachedDuringTheScanComesBeforeNoGPU(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	p.gpuAgent(agentID(1), gpuDevice{gib: 80})
	holder, _ := p.wholeSession("holder", 1, nil)
	if got := schedule(t, newStore(t, p.e), holder); !moved(got, holder) {
		t.Fatalf("outcome = %+v, want the holder placed", got)
	}
	waiting := p.waiting(1, nil)[0]
	config := p.e.Pool.Config()
	dbtest.Trace(config, &limitAfterScan{limit: func() { p.e.LimitUser(p.e.GroupA, 1) }})
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	traced := *p.e
	traced.Pool = pool
	page(t, newStore(t, &traced), 10)
	wantWait(t, p.e, waiting, session.WaitSessionLimit)
}
