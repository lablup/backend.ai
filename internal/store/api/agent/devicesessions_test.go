package agentstore_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestListSessionsOfADevice(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"agent-1", "agent-2"} {
		if _, err := e.reporter.Report(t.Context(), report(name, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	a, other := e.agentByName(t, "agent-1"), e.agentByName(t, "agent-2")
	f := sessionstoretest.NewFixture(t, e.pool)
	f.Provision(a.ID.Runtime())
	domain := f.Domain()
	readable, hidden, user := f.Project(domain), f.Project(domain), f.User(domain)

	gpu, unused := e.device(t, a.ID, deviceRow{name: "gpu-0"}), e.device(t, a.ID, deviceRow{name: "gpu-1"})
	use := func(k uuid.UUID) {
		t.Helper()
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) VALUES ($1, $2, 1024)`, k, gpu); err != nil {
			t.Fatal(err)
		}
	}
	newSession := func(project entity.ProjectID, name, state string, kernels int) entity.SessionID {
		t.Helper()
		id := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: e.group, Name: name, State: state})
		for i := range kernels {
			// A session has one current kernel of an index, so the others are of an earlier run.
			k, _ := f.Kernel(sessionstoretest.KernelSpec{Session: id, Agent: &a.ID, State: state, Earlier: i > 0})
			use(k)
		}
		return id
	}
	running := newSession(readable, "a-running", "running", 2)
	ended := newSession(readable, "b-ended", "terminated", 1)
	secret := newSession(hidden, "c-hidden", "running", 1)
	// A session on the node that did not use the device.
	f.Kernel(sessionstoretest.KernelSpec{Session: f.Session(sessionstoretest.SessionSpec{Project: readable, User: user, Group: e.group}), Agent: &a.ID})

	dev := entity.NewFieldID[agent.NodeDeviceKind](gpu)
	byName := []query.Order[session.OrderField]{{Field: session.OrderName, Direction: query.Asc}}
	ids := func(res query.Result[session.Session]) []entity.SessionID {
		out := []entity.SessionID{}
		for _, s := range res.Items {
			out = append(out, s.ID)
		}
		return out
	}

	res, err := e.store.ListDeviceSessions(e.admin, a.ID, dev, session.SearchInput{Order: byName})
	if got := ids(res); err != nil || res.Total != 3 || len(got) != 3 || got[0] != running || got[1] != ended || got[2] != secret {
		t.Fatalf("superadmin = %v (total %d), %v", ids(res), res.Total, err)
	}

	one := 1
	res, err = e.store.ListDeviceSessions(e.admin, a.ID, dev, session.SearchInput{Order: byName, Page: query.Page{Limit: &one, Offset: &one}})
	if got := ids(res); err != nil || res.Total != 3 || len(got) != 1 || got[0] != ended || !res.HasNext || !res.HasPrevious {
		t.Fatalf("page = %+v, %v", res, err)
	}
	state := session.State("terminated")
	res, err = e.store.ListDeviceSessions(e.admin, a.ID, dev, session.SearchInput{Filter: session.Filter{State: &query.EnumFilter[session.State]{Equals: &state}}})
	if got := ids(res); err != nil || res.Total != 1 || got[0] != ended {
		t.Fatalf("filtered = %+v, %v", res, err)
	}

	for name, tc := range map[string]struct {
		agent  entity.AgentID
		device agent.NodeDeviceID
	}{
		"unused device":           {a.ID, entity.NewFieldID[agent.NodeDeviceKind](unused)},
		"device of another agent": {other.ID, dev},
	} {
		if res, err = e.store.ListDeviceSessions(e.admin, tc.agent, tc.device, session.SearchInput{}); err != nil || res.Total != 0 || len(res.Items) != 0 {
			t.Errorf("%s: %+v, %v", name, res, err)
		}
	}

	ctx := sessionstoretest.Actor(user, rbac.User)
	f.Grant(user, readable.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	if _, err := e.store.ListDeviceSessions(ctx, a.ID, dev, session.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("without READ of the agent = %v, want Forbidden", err)
	}
	f.Grant(user, a.ID.Runtime(), agent.Type(), rbac.PermissionRead)
	res, err = e.store.ListDeviceSessions(ctx, a.ID, dev, session.SearchInput{Order: byName})
	if got := ids(res); err != nil || res.Total != 2 || len(got) != 2 || got[0] != running || got[1] != ended {
		t.Fatalf("partly readable = %v (total %d), %v; want %v and %v without %v", ids(res), res.Total, err, running, ended, secret)
	}
}

// The list holds the sessions Gate.Bulk allows the user, over every page, and no statement reads
// the ids of all the sessions of the device to decide them.
func TestDeviceSessionsAreThoseTheBulkDecisionAllows(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	f := sessionstoretest.NewFixture(t, e.pool)
	f.Provision(a.ID.Runtime())
	gpu := e.device(t, a.ID, deviceRow{name: "gpu-0"})
	dev := entity.NewFieldID[agent.NodeDeviceKind](gpu)
	domain, otherDomain := f.Domain(), f.Domain()
	team, second, personal, abroad := f.Project(domain), f.Project(domain), f.Project(domain), f.Project(otherDomain)
	creator := f.User(domain)
	var all []entity.RuntimeID
	newSession := func(project entity.ProjectID) entity.SessionID {
		t.Helper()
		id := f.Session(sessionstoretest.SessionSpec{Project: project, User: creator, Group: e.group})
		k, _ := f.Kernel(sessionstoretest.KernelSpec{Session: id, Agent: &a.ID})
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) VALUES ($1, $2, 1024)`, k, gpu); err != nil {
			t.Fatal(err)
		}
		all = append(all, id.Runtime())
		return id
	}
	newSession(team)
	newSession(team)
	inSecond := newSession(second)
	inAbroad := newSession(abroad)
	newSession(personal)

	sessionType := entity.SessionKind{}.Type()
	grantEveryBit := func(user entity.UserID, scope entity.RuntimeID) {
		t.Helper()
		for _, bit := range []rbac.Permission{rbac.PermissionCreate, rbac.PermissionRead, rbac.PermissionUpdate} {
			f.Grant(user, scope, sessionType, bit)
		}
	}
	share := func(session entity.SessionID, user entity.UserID, bit rbac.Permission) {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
			return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: user.Runtime(), Entity: session.Runtime()}, bit)
		})
		if err != nil {
			t.Fatal(err)
		}
		grantEveryBit(user, user.Runtime())
	}
	users := []struct {
		name  string
		role  rbac.SystemRole
		setup func(entity.UserID)
		want  int
	}{
		{"project member", rbac.User, func(u entity.UserID) {
			f.Member(u, team)
			f.Grant(u, team.Runtime(), sessionType, rbac.PermissionRead)
		}, 2},
		{"project admin", rbac.User, func(u entity.UserID) { grantEveryBit(u, second.Runtime()) }, 1},
		{"domain admin", rbac.User, func(u entity.UserID) { grantEveryBit(u, domain.Runtime()) }, 4},
		{"personal session owner", rbac.User, func(u entity.UserID) { grantEveryBit(u, personal.Runtime()) }, 1},
		{"shared with READ", rbac.User, func(u entity.UserID) { share(inAbroad, u, rbac.PermissionRead) }, 1},
		{"shared under a cap without READ", rbac.User, func(u entity.UserID) { share(inSecond, u, rbac.PermissionUpdate) }, 0},
		{"no role", rbac.User, func(entity.UserID) {}, 0},
		{"role that is not ready", rbac.User, func(u entity.UserID) {
			grantEveryBit(u, team.Runtime())
			if _, err := e.pool.Exec(t.Context(), `UPDATE roles SET state = 'deleted', deleted_at = now()
				WHERE id IN (SELECT role_id FROM role_user_relations WHERE user_id = $1)`, u.UUID()); err != nil {
				t.Fatal(err)
			}
		}, 0},
		{"monitor", rbac.Monitor, func(entity.UserID) {}, 5},
		{"superadmin", rbac.Superadmin, func(entity.UserID) {}, 5},
	}

	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	tracer := &queryTracer{}
	cfg := e.pool.Config().Copy()
	cfg.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	// Only the reads of the users the permission graph decides go through it: the others have no
	// condition.
	decided := buildStore(t, traced, singletons)

	for _, u := range users {
		t.Run(u.name, func(t *testing.T) {
			id := f.User(domain)
			u.setup(id)
			// Granted last: the role above that is not ready leaves this one out.
			f.Grant(id, a.ID.Runtime(), agent.Type(), rbac.PermissionRead)
			ctx := sessionstoretest.Actor(id, u.role)

			var allowed []entity.RuntimeID
			err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
				d, err := gate.Bulk(ctx, tx, agent.ListDeviceSessionsOperation(), all)
				allowed = d.Allowed
				return err
			})
			if err != nil || len(allowed) != u.want {
				t.Fatalf("Bulk allowed %d sessions, want %d: %v", len(allowed), u.want, err)
			}

			store := e.store
			if u.role == rbac.User {
				store = decided
			}
			var listed []entity.RuntimeID
			limit, offset := 2, 0
			for {
				res, err := store.ListDeviceSessions(ctx, a.ID, dev, session.SearchInput{Page: query.Page{Limit: &limit, Offset: &offset}})
				if err != nil || res.Total != len(allowed) {
					t.Fatalf("total = %d, want %d: %v", res.Total, len(allowed), err)
				}
				for _, s := range res.Items {
					listed = append(listed, s.ID.Runtime())
				}
				if offset += limit; !res.HasNext {
					break
				}
			}
			byID := func(x, y entity.RuntimeID) int { return bytes.Compare(x.UUID[:], y.UUID[:]) }
			slices.SortFunc(listed, byID)
			slices.SortFunc(allowed, byID)
			if !slices.Equal(listed, allowed) {
				t.Errorf("listed %v, Bulk allows %v", listed, allowed)
			}
		})
	}
	tracer.assertSessionsDecidedInPlace(t, "kernel_devices")
}

// queryTracer keeps every statement a pool sends.
type queryTracer struct {
	mu   sync.Mutex
	sent []pgx.TraceQueryStartData
}

func (q *queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.sent = append(q.sent, d)
	return ctx
}

func (*queryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// assertSessionsDecidedInPlace requires every read of the table that relates the sessions to the
// parent to carry the permission condition, and no gate query to name sessions.
func (q *queryTracer) assertSessionsDecidedInPlace(t *testing.T, table string) {
	t.Helper()
	q.mu.Lock()
	defer q.mu.Unlock()
	conditioned := 0
	for _, d := range q.sent {
		if strings.Contains(d.SQL, table) {
			if !strings.Contains(d.SQL, "entity_memberships") {
				t.Errorf("sessions are read without the permission condition: %s", d.SQL)
			}
			conditioned++
		}
		for _, arg := range d.Args {
			if types, ok := arg.([]string); ok && slices.Contains(types, "session") {
				t.Errorf("the gate decides sessions one by one: %s", d.SQL)
			}
		}
	}
	if conditioned == 0 {
		t.Error("no statement reads the sessions with the permission condition")
	}
}

// The sessions of a device are found through the indexes of kernel_devices.
func TestDeviceSessionsIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, _ := agentstore.SessionSpecOf(buildStore(t, pool, rbacstore.Singletons{}))
	stmt, err := spec.Statement(search.Query{
		Where: search.And(
			agentstore.DeviceSessionsCond(entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())), uuid.Must(uuid.NewV7())),
			search.ReadableSession(schema.SessionsID, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))),
		),
		Columns: []schema.AnyCol{spec.IDColumn()},
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&plan); err != nil {
		t.Fatalf("explain: %v\n%s", err, stmt.SQL)
	}
	if !strings.Contains(plan, "ix_kernel_devices_agent_device_id") && !strings.Contains(plan, "uq_kernel_devices_kernel_id_agent_device_id") {
		t.Errorf("no index of kernel_devices is used:\n%s\n%s", stmt.SQL, plan)
	}
	if strings.Contains(plan, `"Seq Scan"`) {
		t.Errorf("the readable condition scans a table:\n%s\n%s", stmt.SQL, plan)
	}
}
