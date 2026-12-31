package sessionstore_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// statements counts the statements a pool sends, savepoints and transaction control left out.
type statements struct {
	mu sync.Mutex
	n  int
}

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	word, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(d.SQL)), " ")
	switch strings.TrimSuffix(word, ";") {
	case "begin", "commit", "rollback", "savepoint", "release":
	default:
		s.mu.Lock()
		defer s.mu.Unlock()
		s.n++
	}
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (s *statements) take() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.n
	s.n = 0
	return n
}

func TestKernelDevices(t *testing.T) {
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	seed.NewCudaMemSlot(t, f.Pool)
	f.Slot("cuda.mem")
	domain := f.Domain()
	project, owner, admin := f.Project(domain), f.User(domain), f.User(domain)
	group := f.Group("gpu")
	agents := []entity.AgentID{f.Agent(group), f.Agent(group), f.Agent(group)}
	f.Grant(owner, project.Runtime(), session.Type(), rbac.PermissionRead)
	f.Grant(admin, project.Runtime(), session.Type(), rbac.PermissionRead)
	for _, a := range agents {
		f.Grant(admin, a.Runtime(), agent.Type(), rbac.PermissionRead)
	}
	// Each kernel has a session of its own, as a group holds one current kernel of an index.
	newSession := func() entity.SessionID {
		return f.Session(sessionstoretest.SessionSpec{Project: project, User: owner, Group: group})
	}

	scan := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	kernel := func(a entity.AgentID, state string) entity.KernelID {
		id, _ := f.Kernel(sessionstoretest.KernelSpec{Session: newSession(), Agent: &a, State: state})
		f.Allocate(id, "cuda.mem", 1024)
		return entity.NewFieldID[entity.KernelKind](id)
	}
	model := scan(`INSERT INTO device_models (display_name, memory) VALUES ('H100', 2048) RETURNING id`)
	give := func(k entity.KernelID, a entity.AgentID, name string) uuid.UUID {
		device := scan(`INSERT INTO agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory, shareable, attributes)
			VALUES ($1, $2, $3, 'gpu.nvidia.com', 'node-1', $3, 2048, true, '{"productName":"H100"}') RETURNING id`, a.UUID(), model, name)
		return scan(`INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) VALUES ($1, $2, 1024) RETURNING id`, k.UUID(), device)
	}
	var got []entity.KernelID
	var rows []session.ReceivedDeviceID
	for i, a := range agents {
		k := kernel(a, "running")
		got = append(got, k)
		rows = append(rows, entity.NewFieldID[session.ReceivedDeviceKind](give(k, a, "GPU-"+string(rune('0'+i)))))
	}
	// A kernel that ran and ended with no record is unknown; one with no GPU got none.
	unknown := kernel(agents[0], "terminated")
	if _, err := pool.Exec(t.Context(), `UPDATE kernels SET started_at = now() WHERE id = $1`, unknown.UUID()); err != nil {
		t.Fatal(err)
	}
	// A kernel from before cuda.mem holds its GPU in cuda.device, cuda.shares or a MIG slot.
	var earlier []entity.KernelID
	for _, slot := range []string{session.SlotCudaDevice, session.SlotCudaShares, "cuda.device:1g.5gb-mig"} {
		f.Slot(slot)
		id, _ := f.Kernel(sessionstoretest.KernelSpec{Session: newSession(), Agent: &agents[0], State: "terminated"})
		f.Allocate(id, slot, 1)
		if _, err := pool.Exec(t.Context(), `UPDATE kernels SET started_at = now() WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		earlier = append(earlier, entity.NewFieldID[entity.KernelKind](id))
	}
	cancelled := kernel(agents[0], "cancelled")
	bare, _ := f.Kernel(sessionstoretest.KernelSpec{Session: newSession(), State: "terminated"})
	none := entity.NewFieldID[entity.KernelKind](bare)
	f.Slot("cpu")
	ran, _ := f.Kernel(sessionstoretest.KernelSpec{Session: newSession(), Agent: &agents[0], State: "terminated"})
	f.Allocate(ran, "cpu", 1)
	if _, err := pool.Exec(t.Context(), `UPDATE kernels SET started_at = now() WHERE id = $1`, ran); err != nil {
		t.Fatal(err)
	}
	cpuOnly := entity.NewFieldID[entity.KernelKind](ran)

	count := &statements{}
	cfg := pool.Config().Copy()
	cfg.ConnConfig.Tracer = count
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(traced, nil, nil, ""), Gate: f.Gate(), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   &waker{},
	})
	if err != nil {
		t.Fatal(err)
	}
	read := func(user entity.UserID, ids ...entity.KernelID) map[entity.KernelID][]session.ReceivedDevice {
		t.Helper()
		res, err := store.KernelDevicesOf(sessionstoretest.Actor(user, rbac.User), ids)
		if err != nil || len(res.Failed) != 0 {
			t.Fatalf("KernelDevicesOf = %+v, %v", res, err)
		}
		out := map[entity.KernelID][]session.ReceivedDevice{}
		for _, l := range res.Successes {
			out[l.KernelID] = l.Devices
		}
		return out
	}

	mine := read(owner, append([]entity.KernelID{got[0], unknown, none, cpuOnly, cancelled}, earlier...)...)
	for _, id := range earlier {
		if d := mine[id]; d != nil {
			t.Errorf("GPU in an earlier slot = %#v, want nil", d)
		}
	}
	if d := mine[cancelled]; d == nil || len(d) != 0 {
		t.Errorf("cancelled before it ran = %#v, want empty", d)
	}
	if d := mine[got[0]]; len(d) != 1 || d[0].Memory != "1024" || d[0].DeviceModelID == nil || d[0].DeviceModelID.UUID() != model || d[0].Node != nil {
		t.Errorf("without READ of the agent = %+v", d)
	}
	if d := mine[unknown]; d != nil {
		t.Errorf("unknown = %+v, want nil", d)
	}
	if d := mine[none]; d == nil || len(d) != 0 {
		t.Errorf("no GPU = %#v, want empty", d)
	}
	if d := mine[cpuOnly]; d == nil || len(d) != 0 {
		t.Errorf("ran with no GPU = %#v, want empty", d)
	}
	if d := read(admin, got[0])[got[0]]; len(d) != 1 || d[0].Node == nil || d[0].Node.DeviceUUID == nil || *d[0].Node.DeviceUUID != "GPU-0" ||
		d[0].Node.Driver != "gpu.nvidia.com" || d[0].Node.Pool != "node-1" || d[0].Node.DeviceName != "GPU-0" ||
		string(d[0].Node.Attributes) != `{"productName": "H100"}` {
		t.Errorf("with READ of the agent = %+v", d)
	}

	// The statements of the decisions and the reads do not grow with the kernels.
	count.take()
	read(admin, got[0])
	one := count.take()
	read(admin, got...)
	if three := count.take(); one == 0 || three != one {
		t.Errorf("statements: %d for one kernel, %d for three on three agents", one, three)
	}

	byID, err := store.BulkGetKernelDevices(sessionstoretest.Actor(owner, rbac.User), rows)
	if err != nil || len(byID.Successes) != 3 || byID.Successes[0].Node != nil {
		t.Errorf("BulkGetKernelDevices = %+v, %v", byID, err)
	}
	stranger := sessionstoretest.Actor(f.User(domain), rbac.User)
	byID, err = store.BulkGetKernelDevices(stranger, rows)
	if err != nil || len(byID.Successes) != 0 || len(byID.Failed) != 3 {
		t.Errorf("BulkGetKernelDevices of a stranger = %+v, %v", byID, err)
	}
	res, err := store.KernelDevicesOf(stranger, got)
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 3 {
		t.Errorf("KernelDevicesOf of a stranger = %+v, %v", res, err)
	}
}
