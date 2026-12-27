package agentstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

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

// The sessions of a device are found through the indexes of kernel_devices.
func TestDeviceSessionsIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, _ := agentstore.SessionSpecOf(buildStore(t, pool, rbacstore.Singletons{}))
	stmt, err := spec.Statement(search.Query{
		Where:   agentstore.DeviceSessionsCond(entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())), uuid.Must(uuid.NewV7())),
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
}
