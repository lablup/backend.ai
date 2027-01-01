package replicaallocation

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation/internal/sqlgen"
)

const replicaType entity.Type = "replica"

// Writer writes the allocations of replicas. Build it with New.
type Writer struct {
	q *sqlgen.Queries
}

// New returns the Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// Placement is what a placed replica holds on its agent.
type Placement struct {
	Replica uuid.UUID
	// Slots are the quantities the replica holds. A GPU counts as held only with its cuda.mem.
	Slots []Slot
	// Devices are the GPU devices the replica got, whole or in part.
	Devices []Device
}

// Slot is the quantity of one resource slot, a decimal text.
type Slot struct {
	Name     string
	Quantity string
}

// Device is a device of the agent and the memory in bytes the replica got of it, a decimal text:
// the memory of the device for a whole one, the part it got for a shared one.
type Device struct {
	AgentDeviceID uuid.UUID
	Memory        string
}

// check rejects a slot or a device named twice.
func (p Placement) check() error {
	slots := map[string]bool{}
	for _, s := range p.Slots {
		if slots[s.Name] {
			return invalid("a resource slot is named twice")
		}
		slots[s.Name] = true
	}
	devices := map[uuid.UUID]bool{}
	for _, d := range p.Devices {
		if devices[d.AgentDeviceID] {
			return invalid("a device is named twice")
		}
		devices[d.AgentDeviceID] = true
	}
	return nil
}

func invalid(msg string) error {
	return errcode.NewEntity(replicaType, errcode.Update, errcode.InvalidInput).WithMsg(msg)
}

// Record writes the allocations and devices of the placement on the agent of the replica
// (replicas.agent_id) and adds the quantities to the used quantity of that agent. A slot or a
// device the replica has a record of is left as it is. It fails for a replica that does not exist
// or has no agent, a slot or a device named twice, an unknown slot name and a device that is not
// of the agent; the caller rolls back then. A transaction calls it for one replica only and does
// not Free another replica (see the package comment).
func (w *Writer) Record(ctx context.Context, tx pgx.Tx, p Placement) error {
	if err := p.check(); err != nil {
		return err
	}
	agent, err := w.q.LockReplica(ctx, tx, p.Replica)
	if err != nil {
		return translate(err, "lock the replica")
	}
	if agent == nil {
		return errcode.NewEntity(replicaType, errcode.Update, errcode.Conflict).WithMsg("the replica has no agent")
	}
	// A statement of its own: the next ones read what was committed while it waited.
	if err := w.q.LockAgent(ctx, tx, agent.UUID()); err != nil {
		return translate(err, "lock the agent of the replica")
	}
	slots := sqlgen.RecordAllocationsParams{ReplicaID: p.Replica, AgentID: agent.UUID()}
	for _, s := range p.Slots {
		slots.SlotNames = append(slots.SlotNames, s.Name)
		slots.Quantities = append(slots.Quantities, s.Quantity)
	}
	known, err := w.q.RecordAllocations(ctx, tx, slots)
	if err != nil {
		return translate(err, "record the allocations of the replica")
	}
	if known != int64(len(p.Slots)) {
		return invalid("unknown resource slot")
	}
	devices := sqlgen.RecordDevicesParams{ReplicaID: p.Replica, AgentID: agent.UUID()}
	for _, d := range p.Devices {
		devices.AgentDeviceIds = append(devices.AgentDeviceIds, d.AgentDeviceID)
		devices.Memories = append(devices.Memories, d.Memory)
	}
	found, err := w.q.RecordDevices(ctx, tx, devices)
	if err != nil {
		return translate(err, "record the devices of the replica")
	}
	if found != int64(len(p.Devices)) {
		return invalid("a device is not of the agent of the replica")
	}
	return nil
}

// Free frees the allocations of the replicas that are not freed and takes their quantities off the
// used quantity of their agents. The device records stay. It waits for a record of one of the
// replicas. It locks no agent: it only lowers used, so a placement that reads the old value
// takes no more than is free.
func (w *Writer) Free(ctx context.Context, tx pgx.Tx, replicas []uuid.UUID) error {
	if err := w.q.LockReplicas(ctx, tx, replicas); err != nil {
		return translate(err, "lock the replicas")
	}
	if err := w.q.LockAgentResources(ctx, tx, replicas); err != nil {
		return translate(err, "lock the resources of the agents")
	}
	if err := w.q.FreeAllocations(ctx, tx, replicas); err != nil {
		return translate(err, "free the allocations of the replicas")
	}
	return nil
}

func translate(err error, doing string) error {
	return db.TranslateError(fmt.Errorf("%s: %w", doing, err), replicaType, errcode.Update)
}
