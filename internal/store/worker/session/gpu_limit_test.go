package workersession_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// gpuSession adds a pending session whose kernel asks for a memory share of cuda.mem or, with
// devices above 0, for whole devices.
func (p *parity) gpuSession(name, memory string, devices int32) uuid.UUID {
	p.e.T.Helper()
	id, kernel := p.e.AddSession(p.e.GroupA, name)
	p.ask(kernel, p.cuda, memory)
	if devices > 0 {
		p.askDevices(kernel, devices)
	}
	return id
}

// limitUserMemory gives the user a policy that limits the total of cuda.mem.
func (p *parity) limitUserMemory(limit string) {
	p.e.T.Helper()
	policy := p.e.Policy(100)
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES (@p1, @p2, 'total', @p3)`,
			pgx.NamedArgs{"p1": policy, "p2": p.cuda, "p3": limit})
	})
	p.e.SetUserPolicy(policy)
}

func (p *parity) heldMemory(session uuid.UUID) string {
	p.e.T.Helper()
	var got string
	err := p.e.Pool.QueryRow(p.e.T.Context(), `SELECT COALESCE(sum(a.requested), 0)::bigint::text FROM resource_allocations a
		JOIN kernels k ON k.id = a.kernel_id WHERE k.session_id = $1 AND a.resource_slot_type_id = $2`, session, p.cuda).Scan(&got)
	if err != nil {
		p.e.T.Fatal(err)
	}
	return got
}

// A request of whole devices counts the memory of the devices of its agent against the limit of
// cuda.mem, though its own request is 0.
func TestAWholeDeviceRequestIsLimitedByTheMemoryOfTheUserPolicy(t *testing.T) {
	gib := func(n int) string { return fmt.Sprint(int64(n) << 30) }
	for name, tc := range map[string]struct {
		limit string
		want  bool
	}{
		"limit of 16 GiB":  {gib(16), false},
		"limit of 100 GiB": {gib(100), true},
	} {
		t.Run(name, func(t *testing.T) {
			p := newParity(t)
			p.agent(parityAgent{id: agentID(1), arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8"), p.cuda: full(gib(160))}, gpu: &gpu{2, gib(80)}})
			p.limitUserMemory(tc.limit)
			s := p.gpuSession("whole", "0", 1)
			out := schedule(t, newStore(t, p.e), s)
			if got := moved(out, s); got != tc.want {
				t.Fatalf("outcome = %+v, want placed %v", out, tc.want)
			}
			if tc.want {
				if got := p.heldMemory(s); got != gib(80) {
					t.Errorf("requested cuda.mem after the placement = %s, want the 80 GiB of the device", got)
				}
			} else if got := p.e.State(s); got != "pending" {
				t.Errorf("state = %s, want pending", got)
			}
		})
	}
}

// A request of memory after a whole device is held counts the memory the device took.
func TestAMemoryShareAfterAWholeDeviceIsLimitedByWhatTheDeviceTook(t *testing.T) {
	gib := func(n int) string { return fmt.Sprint(int64(n) << 30) }
	p := newParity(t)
	p.agent(parityAgent{id: agentID(1), arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8"), p.cuda: full(gib(160))}, gpu: &gpu{2, gib(80)}})
	p.limitUserMemory(gib(100))
	whole := p.gpuSession("whole", "0", 1)
	store := newStore(t, p.e)
	if out := schedule(t, store, whole); !moved(out, whole) {
		t.Fatalf("outcome = %+v, want the whole device placed", out)
	}
	share := p.gpuSession("share", gib(30), 0)
	out := schedule(t, store, share)
	if moved(out, share) {
		t.Fatalf("outcome = %+v, want the share of 30 GiB to wait: 80 GiB of the device and 30 GiB pass 100 GiB", out)
	}
	small := p.gpuSession("small", gib(10), 0)
	if out := schedule(t, store, small); !moved(out, small) {
		t.Fatalf("outcome = %+v, want 80 GiB and 10 GiB to stay within 100 GiB", out)
	}
}

// Memory shares and whole devices of one batch settle on one agent: the devices the shares take
// are not free for a whole-device request.
func TestSharesAndWholeDevicesSettleOnOneAgent(t *testing.T) {
	gib := func(n int) string { return fmt.Sprint(int64(n) << 30) }
	p := newParity(t)
	agent := agentID(1)
	p.agent(parityAgent{id: agent, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8"), p.cuda: full(gib(80))}, gpu: &gpu{2, gib(40)}})
	whole := p.gpuSession("whole", "0", 1)
	share := p.gpuSession("share", gib(10), 0)
	another := p.gpuSession("another", "0", 1)
	out := schedule(t, newStore(t, p.e), whole, share, another)
	if !moved(out, whole, share) || len(out.Waiting) != 1 || out.Waiting[0].UUID() != another {
		t.Fatalf("outcome = %+v, want the whole device and the share placed and the second whole device waiting", out)
	}
	var reserved string
	err := p.e.Pool.QueryRow(t.Context(), `SELECT reserved::bigint::text FROM agent_resources WHERE agent_id = $1 AND resource_slot_type_id = $2`, agent, p.cuda).Scan(&reserved)
	if err != nil || reserved != gib(50) {
		t.Errorf("reserved cuda.mem = %s, %v, want 50 GiB: the 40 GiB device and the 10 GiB share", reserved, err)
	}
	var free int32
	if err := p.e.Pool.QueryRow(t.Context(), `SELECT agent_free_cuda_devices($1)`, agent).Scan(&free); err != nil || free != 0 {
		t.Errorf("free devices = %d, %v, want 0", free, err)
	}
}
