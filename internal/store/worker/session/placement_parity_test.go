package workersession_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// room is the quantities of one slot of an agent.
type room struct{ capacity, prereserved, reserved, used string }

func full(capacity string) room {
	return room{capacity: capacity, prereserved: "0", reserved: "0", used: "0"}
}

type parityAgent struct {
	id    uuid.UUID
	arch  string
	rooms map[uuid.UUID]room
	// gpu is the devices of the agent, with no model name.
	gpu *gpu
	// shareable is the number of devices that several claims can share, nil when it is not reported.
	shareable *int32
}

// gpu is the devices of an agent: the number and the memory of one.
type gpu struct {
	count  int32
	memory string
}

// parity is the fixture of one case: the agents of GroupA, the slots and the session.
type parity struct {
	e       *sessiontest.Env
	cpu     uuid.UUID
	mem     uuid.UUID
	cuda    uuid.UUID
	session uuid.UUID
	kernels []uuid.UUID
}

func agentID(n byte) uuid.UUID { return uuid.UUID{0: 0, 6: 0x70, 8: 0x80, 15: n} }

func newParity(t *testing.T) *parity {
	t.Helper()
	e := sessiontest.New(t, dbtest.New(t))
	p := &parity{e: e, cpu: e.Slot}
	// dbtest.New has the slot type mem.
	if err := e.Pool.QueryRow(t.Context(), `SELECT id FROM resource_slot_types WHERE slot_name = 'mem'`).Scan(&p.mem); err != nil {
		t.Fatal(err)
	}
	seed.NewCudaMemSlot(t, e.Pool)
	if err := e.Pool.QueryRow(t.Context(), `SELECT id FROM resource_slot_types WHERE slot_name = 'cuda.mem'`).Scan(&p.cuda); err != nil {
		t.Fatal(err)
	}
	p.session, _ = e.AddSession(e.GroupA, "parity")
	p.kernels = []uuid.UUID{p.kernelOf()}
	return p
}

func (p *parity) kernelOf() uuid.UUID {
	var id uuid.UUID
	if err := p.e.Pool.QueryRow(p.e.T.Context(), `SELECT id FROM kernels WHERE session_id = $1`, p.session).Scan(&id); err != nil {
		p.e.T.Fatal(err)
	}
	return id
}

func (p *parity) agent(a parityAgent) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO agents (id, name, resource_group_id, version, architecture) VALUES (@p1, @p2, @p3, '1', @p4)`,
			pgx.NamedArgs{"p1": a.id, "p2": "agent-" + a.id.String(), "p3": p.e.GroupA, "p4": a.arch})
		p.e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('node', @p1, 'agent', @p2, 'alive', now(), '{}')`, pgx.NamedArgs{"p1": "agent-" + a.id.String(), "p2": a.id})
		for slot, r := range a.rooms {
			args := pgx.NamedArgs{"p1": a.id, "p2": slot, "p3": r.capacity, "p4": r.prereserved, "p5": r.reserved, "p6": r.used}
			p.e.Exec(tx, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity, prereserved, reserved, used)
				VALUES (@p1, @p2, @p3, @p4, @p5, @p6)`, args)
		}
		if a.gpu == nil {
			return
		}
		shareable := a.gpu.count
		if a.shareable != nil {
			shareable = *a.shareable
		}
		for i := range a.gpu.count {
			p.device(tx, a.id, agentDevice{memory: a.gpu.memory, shareable: i < shareable})
		}
	})
}

// ask sets what a kernel asks of a slot.
func (p *parity) ask(kernel, slot uuid.UUID, quantity string) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `DELETE FROM resource_allocations WHERE kernel_id = @p1 AND resource_slot_type_id = @p2`, pgx.NamedArgs{"p1": kernel, "p2": slot})
		p.e.Exec(tx, `INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@p1, @p3, @p2)`, pgx.NamedArgs{"p1": kernel, "p2": slot, "p3": quantity})
	})
}

func (p *parity) designate(agent uuid.UUID) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO session_agent_relations (session_id, agent_id) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": p.session, "p2": agent})
	})
}

// lose sets the runtime object of the agent to lost.
func (p *parity) lose(agent uuid.UUID) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_type = 'agent' AND target_id = @p1`, pgx.NamedArgs{"p1": agent})
	})
}

func (p *parity) secondKernel() uuid.UUID {
	p.e.T.Helper()
	var group uuid.UUID
	if err := p.e.Pool.QueryRow(p.e.T.Context(), `SELECT id FROM kernel_groups WHERE session_id = $1`, p.session).Scan(&group); err != nil {
		p.e.T.Fatal(err)
	}
	return p.kernelIn(group)
}

// otherGroupKernel adds a kernel in a new kernel group of the architecture.
func (p *parity) otherGroupKernel(arch string) uuid.UUID {
	p.e.T.Helper()
	group := uuid.Must(uuid.NewV7())
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture) VALUES (@p1, @p2, 'sub', 1, 'img', @p3)`,
			pgx.NamedArgs{"p1": group, "p2": p.session, "p3": arch})
	})
	return p.kernelIn(group)
}

func (p *parity) kernelIn(group uuid.UUID) uuid.UUID {
	p.e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
			VALUES (@p1, @p2, @p3, 2, 1, 'sub1', 'pending', now(), now())`, pgx.NamedArgs{"p1": id, "p2": p.session, "p3": group})
	})
	return id
}

// nodes reads the alive, schedulable agents of the group with their free quantity.
func (p *parity) nodes(ctx context.Context, tx pgx.Tx) (nodes []session.PlacementNode, err error) {
	rows, err := tx.Query(ctx, `SELECT a.id, a.architecture,
			EXISTS (SELECT 1 FROM session_agent_relations d WHERE d.session_id = $2 AND d.agent_id = a.id)
		FROM agents a
		WHERE a.resource_group_id = $1 AND a.schedulable
			AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
			AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive')`,
		p.e.GroupA, p.session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		n := session.PlacementNode{Free: session.Quantities{}}
		if err := rows.Scan(&n.ID, &n.Architecture, &n.Designated); err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

// free reads the free quantity of each slot of an agent.
func (p *parity) free(ctx context.Context, tx pgx.Tx, agent uuid.UUID) (session.Quantities, error) {
	rows, err := tx.Query(ctx, `SELECT t.slot_name, (r.capacity - r.prereserved - r.reserved - r.used)::text FROM agent_resources r JOIN resource_slot_types t ON t.id = r.resource_slot_type_id WHERE r.agent_id = $1`, agent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return quantities(rows)
}

// demand reads what the kernels ask of each slot.
func (p *parity) demand(ctx context.Context, tx pgx.Tx, kernels []uuid.UUID) (session.Quantities, error) {
	rows, err := tx.Query(ctx, `SELECT t.slot_name, sum(a.requested)::text FROM resource_allocations a JOIN resource_slot_types t ON t.id = a.resource_slot_type_id WHERE a.kernel_id = ANY($1) AND a.freed_at IS NULL GROUP BY t.slot_name`, kernels)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return quantities(rows)
}

func quantities(rows pgx.Rows) (session.Quantities, error) {
	out := session.Quantities{}
	for rows.Next() {
		var slot, q string
		if err := rows.Scan(&slot, &q); err != nil {
			return nil, err
		}
		out[slot], _ = new(big.Rat).SetString(q)
	}
	return out, rows.Err()
}

// architectures reads the architectures of the kernel groups of the kernels.
func (p *parity) architectures(ctx context.Context, tx pgx.Tx, kernels []uuid.UUID) (out []string, err error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT g.architecture::text FROM kernels k JOIN kernel_groups g ON g.id = k.kernel_group_id WHERE k.id = ANY($1) AND g.architecture IS NOT NULL`, kernels)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// askDevices sets the number of whole devices each kernel of the group of the kernel asks for.
func (p *parity) askDevices(kernel uuid.UUID, n int32) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE kernel_groups SET cuda_devices = @p2 WHERE id = (SELECT kernel_group_id FROM kernels WHERE id = @p1)`, pgx.NamedArgs{"p1": kernel, "p2": n})
	})
}

// placement reads the rows the way the API reads them and returns the agent Placement picks.
func (p *parity) placement(ctx context.Context, tx pgx.Tx, kernels []uuid.UUID, strict bool) (uuid.UUID, bool, error) {
	nodes, err := p.nodes(ctx, tx)
	if err != nil {
		return uuid.Nil, false, err
	}
	for i := range nodes {
		if nodes[i].Free, err = p.free(ctx, tx, nodes[i].ID); err != nil {
			return uuid.Nil, false, err
		}
	}
	req := session.PlacementRequest{}
	if req.Demand, err = p.demand(ctx, tx, kernels); err != nil {
		return uuid.Nil, false, err
	}
	if req.Architectures, err = p.architectures(ctx, tx, kernels); err != nil {
		return uuid.Nil, false, err
	}
	var names bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM session_agent_relations WHERE session_id = $1)`, p.session).Scan(&names); err != nil {
		return uuid.Nil, false, err
	}
	req.OnlyDesignated = strict && names
	n, ok := session.Placement{Nodes: nodes}.Pick(req)
	return n.ID, ok, nil
}

// same asserts that FindAgents of the worker and Placement pick the same agent, or none.
func (p *parity) same(kernels []uuid.UUID, strict bool, want uuid.UUID) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		ctx := p.e.T.Context()
		rows, err := sqlgen.New().FindAgents(ctx, tx, sqlgen.FindAgentsParams{
			ResourceGroupID: entity.NewID[entity.ResourceGroupKind](p.e.GroupA), SessionID: entity.NewID[entity.SessionKind](p.session),
			Strict: strict, KernelIds: kernels, MaxAgents: pgtype.Int4{Int32: 1, Valid: true},
		})
		if err != nil {
			p.e.T.Fatal(err)
		}
		sqlOK, found := len(rows) > 0, uuid.Nil
		if sqlOK {
			found = rows[0].ID.UUID()
		}
		got, goOK, err := p.placement(ctx, tx, kernels, strict)
		if err != nil {
			p.e.T.Fatal(err)
		}
		if sqlOK != goOK || (sqlOK && found != got) {
			p.e.T.Fatalf("FindAgents = %v, %v; Placement = %v, %v", found, sqlOK, got, goOK)
		}
		if want == uuid.Nil && sqlOK || want != uuid.Nil && (!sqlOK || found != want) {
			p.e.T.Fatalf("picked %v, %v; want %v", found, sqlOK, want)
		}
	})
}

// FindAgents of the worker and session.Placement, which the compute schedule of the API uses,
// pick the same agent for the same rows of a request with no GPU. The GPU rules of the placement
// are in gpu_placement_test.
func TestFindAgentAndPlacementPickTheSameAgent(t *testing.T) {
	a, b, c := agentID(1), agentID(2), agentID(3)
	t.Run("the lowest id that fits", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.same(p.kernels, false, a)
	})
	t.Run("a designated agent first, and only it when strict", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.designate(b)
		p.same(p.kernels, false, b)
		p.same(p.kernels, true, b)
	})
	t.Run("a strict request whose designated agent has no room", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("1")}})
		p.designate(b)
		p.same(p.kernels, true, uuid.Nil)
		p.same(p.kernels, false, a)
	})
	t.Run("another architecture", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: a, arch: "aarch64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.same(p.kernels, false, b)
	})
	t.Run("a slot the agent lacks", func(t *testing.T) {
		p := newParity(t)
		p.ask(p.kernels[0], p.mem, "1")
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8"), p.mem: full("4")}})
		p.same(p.kernels, false, b)
	})
	t.Run("one of several slots is short", func(t *testing.T) {
		p := newParity(t)
		p.ask(p.kernels[0], p.mem, "4")
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8"), p.mem: full("3")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8"), p.mem: full("4")}})
		p.same(p.kernels, false, b)
	})
	t.Run("prereserved, reserved and used are taken off", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: {capacity: "8", prereserved: "3", reserved: "2", used: "2"}}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: {capacity: "8", prereserved: "3", reserved: "2", used: "1"}}})
		p.agent(parityAgent{id: c, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.same(p.kernels, false, b)
	})
	t.Run("the fraction of a decimal", func(t *testing.T) {
		p := newParity(t)
		p.ask(p.kernels[0], p.cpu, "1.500001")
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("1.500000")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("1.500001")}})
		p.same(p.kernels, false, b)
	})
	t.Run("strict with no designated agent", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.same(p.kernels, true, a)
	})
	t.Run("kernel groups of different architectures", func(t *testing.T) {
		p := newParity(t)
		other := p.otherGroupKernel("aarch64")
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "aarch64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.same(append(p.kernels, other), false, uuid.Nil)
		p.same(p.kernels, false, a)
	})
	t.Run("no agent", func(t *testing.T) {
		p := newParity(t)
		p.same(p.kernels, false, uuid.Nil)
	})
	t.Run("a node label value the group does not select", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		environment := uuid.Must(uuid.NewV7())
		p.e.Tx(func(tx pgx.Tx) {
			p.e.Exec(tx, `INSERT INTO resource_group_node_label_values (resource_group_id, execution_environment_id, value, position) VALUES (@p1, @p2, 'kept', 1)`,
				pgx.NamedArgs{"p1": p.e.GroupA, "p2": environment})
			p.e.Exec(tx, `UPDATE agents SET execution_environment_id = @p2, node_label_value = CASE WHEN id = @p1 THEN 'changed' ELSE 'kept' END`,
				pgx.NamedArgs{"p1": a, "p2": environment})
		})
		p.same(p.kernels, false, b)
		p.e.Tx(func(tx pgx.Tx) {
			for id, want := range map[uuid.UUID]bool{a: false, b: true} {
				got, err := sqlgen.New().LockAgent(t.Context(), tx, entity.NewID[entity.AgentKind](id))
				if err != nil || got.Selected != want {
					t.Errorf("LockAgent %s = %+v, %v, want selected %v", id, got, err, want)
				}
			}
		})
	})
	t.Run("only an agent that is not alive has room", func(t *testing.T) {
		p := newParity(t)
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("8")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("0")}})
		p.lose(a)
		p.same(p.kernels, false, uuid.Nil)
	})
	t.Run("the kernel placed before is counted", func(t *testing.T) {
		p := newParity(t)
		p.ask(p.kernels[0], p.cpu, "3")
		second := p.secondKernel()
		p.ask(second, p.cpu, "3")
		p.agent(parityAgent{id: a, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("4")}})
		p.agent(parityAgent{id: b, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("4")}})
		p.same(p.kernels, false, a)
		p.e.Tx(func(tx pgx.Tx) {
			got, err := sqlgen.New().ReserveAllocations(t.Context(), tx, sqlgen.ReserveAllocationsParams{KernelIds: p.kernels, AgentIds: []uuid.UUID{a}})
			if err != nil || got.Reserved != got.Expected {
				t.Fatalf("reserve = %+v, %v", got, err)
			}
		})
		p.same([]uuid.UUID{second}, false, b)
	})
}
