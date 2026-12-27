package sessionstore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// KernelDevicesOf reads the GPUs of each kernel of ids, one answer per id. The caller needs the
// READ of the session of the kernel; the identity and the location of a device also need the
// READ of its agent and are left out without it. The rows of all kernels are read once and the
// agents are decided in one call. A read records no audit entry.
func (s *Store) KernelDevicesOf(ctx context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.KernelDeviceList], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &kernelDevicesByKernel{s: s, ids: ids})
}

// BulkGetKernelDevices reads GPUs kernels got by their own id, under the rules of
// KernelDevicesOf.
func (s *Store) BulkGetKernelDevices(ctx context.Context, ids []session.ReceivedDeviceID) (query.Partial[session.ReceivedDeviceID, session.ReceivedDevice], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &kernelDevicesByID{s: s, ids: ids})
}

// kernelDevicesByKernel is the bulk read of KernelDevicesOf.
type kernelDevicesByKernel struct {
	s      *Store
	ids    []entity.KernelID
	owners map[entity.KernelID]entity.SessionID
	lists  map[entity.KernelID]session.KernelDeviceList
}

func (*kernelDevicesByKernel) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: session.ListKernelDevicesOperation(), Kind: rbac.BulkFieldOwners}
}

func (*kernelDevicesByKernel) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *kernelDevicesByKernel) Items() []entity.KernelID { return r.ids }

func (*kernelDevicesByKernel) Targets(entity.KernelID) []entity.RuntimeID { return nil }

func (r *kernelDevicesByKernel) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.KernelID) ([]entity.RuntimeID, error) {
	if err := r.load(ctx, tx, items); err != nil {
		return nil, err
	}
	return runtimeOwners(r.owners, items), nil
}

// load reads the owner and the devices of each kernel of ids.
func (r *kernelDevicesByKernel) load(ctx context.Context, tx pgx.Tx, ids []entity.KernelID) error {
	records, err := r.s.q.ListKernelDeviceRecords(ctx, tx, sqlgen.ListKernelDeviceRecordsParams{
		Ids: fieldUUIDs(ids), GpuSlots: []string{session.SlotCudaMem, session.SlotCudaDevice, session.SlotCudaShares},
	})
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Read)
	}
	kernels := make([]uuid.UUID, len(records))
	for i, k := range records {
		kernels[i] = k.ID
	}
	devices, err := r.s.receivedDevices(ctx, tx, kernels)
	if err != nil {
		return err
	}
	r.owners = make(map[entity.KernelID]entity.SessionID, len(records))
	r.lists = make(map[entity.KernelID]session.KernelDeviceList, len(records))
	for _, k := range records {
		id := entity.NewFieldID[entity.KernelKind](k.ID)
		r.owners[id] = k.SessionID
		record := session.KernelDeviceRecord{
			GPU: k.Gpu, State: session.KernelState(k.State), Started: k.Started, Exited: k.Exited, Recorded: len(devices[id]) > 0,
		}
		list := session.KernelDeviceList{KernelID: id}
		if !record.Unknown() {
			list.Devices = append([]session.ReceivedDevice{}, devices[id]...)
		}
		r.lists[id] = list
	}
	return nil
}

func (r *kernelDevicesByKernel) Read(ctx context.Context, tx pgx.Tx, id entity.KernelID) (session.KernelDeviceList, error) {
	if r.lists == nil {
		if err := r.load(ctx, tx, []entity.KernelID{id}); err != nil {
			return session.KernelDeviceList{}, err
		}
	}
	list, ok := r.lists[id]
	if !ok {
		return session.KernelDeviceList{}, errcode.NewEntity(entity.KernelKind{}.FieldType(), errcode.Read, errcode.NotFound)
	}
	return list, nil
}

// kernelDevicesByID is the bulk read of BulkGetKernelDevices.
type kernelDevicesByID struct {
	s       *Store
	ids     []session.ReceivedDeviceID
	owners  map[session.ReceivedDeviceID]entity.SessionID
	devices map[session.ReceivedDeviceID]session.ReceivedDevice
}

func (*kernelDevicesByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: session.BulkGetReceivedDevicesOperation(), Kind: rbac.BulkFieldOwners}
}

func (*kernelDevicesByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *kernelDevicesByID) Items() []session.ReceivedDeviceID { return r.ids }

func (*kernelDevicesByID) Targets(session.ReceivedDeviceID) []entity.RuntimeID { return nil }

func (r *kernelDevicesByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []session.ReceivedDeviceID) ([]entity.RuntimeID, error) {
	if err := r.load(ctx, tx, items); err != nil {
		return nil, err
	}
	return runtimeOwners(r.owners, items), nil
}

// load reads the owner and the row of each device of ids.
func (r *kernelDevicesByID) load(ctx context.Context, tx pgx.Tx, ids []session.ReceivedDeviceID) error {
	rows, err := r.s.q.ListKernelDeviceOwners(ctx, tx, fieldUUIDs(ids))
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Read)
	}
	r.owners = make(map[session.ReceivedDeviceID]entity.SessionID, len(rows))
	kernels := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		r.owners[entity.NewFieldID[session.ReceivedDeviceKind](row.ID)] = row.SessionID
		kernels[i] = row.KernelID
	}
	slices.SortFunc(kernels, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	lists, err := r.s.receivedDevices(ctx, tx, slices.Compact(kernels))
	if err != nil {
		return err
	}
	r.devices = map[session.ReceivedDeviceID]session.ReceivedDevice{}
	for _, list := range lists {
		for _, d := range list {
			r.devices[d.ID] = d
		}
	}
	return nil
}

func (r *kernelDevicesByID) Read(ctx context.Context, tx pgx.Tx, id session.ReceivedDeviceID) (session.ReceivedDevice, error) {
	if r.devices == nil {
		if err := r.load(ctx, tx, []session.ReceivedDeviceID{id}); err != nil {
			return session.ReceivedDevice{}, err
		}
	}
	d, ok := r.devices[id]
	if !ok {
		return session.ReceivedDevice{}, errcode.NewEntity(session.ReceivedDeviceKind{}.FieldType(), errcode.Read, errcode.NotFound)
	}
	return d, nil
}

// receivedDevices reads the devices of the kernels in one query and decides the READ of their
// agents in one call. A device of an agent the acting user may not read has no Node.
func (s *Store) receivedDevices(ctx context.Context, tx pgx.Tx, kernels []uuid.UUID) (map[entity.KernelID][]session.ReceivedDevice, error) {
	rows, err := s.q.ListKernelDevices(ctx, tx, kernels)
	if err != nil {
		return nil, db.TranslateError(err, session.Type(), errcode.Read)
	}
	agents := make([]entity.RuntimeID, 0, len(rows))
	seen := make(map[entity.AgentID]struct{}, len(rows))
	for _, row := range rows {
		if _, ok := seen[row.AgentID]; !ok {
			seen[row.AgentID] = struct{}{}
			agents = append(agents, row.AgentID.Runtime())
		}
	}
	readableAgents := map[entity.RuntimeID]struct{}{}
	if len(agents) > 0 {
		decision, err := s.gate.Bulk(ctx, tx, agent.KernelDeviceAgentsOperation(), agents)
		if err != nil {
			return nil, err
		}
		for _, id := range decision.Allowed {
			readableAgents[id] = struct{}{}
		}
	}
	out := make(map[entity.KernelID][]session.ReceivedDevice, len(kernels))
	for _, row := range rows {
		d := session.ReceivedDevice{
			ID: entity.NewFieldID[session.ReceivedDeviceKind](row.ID), KernelID: entity.NewFieldID[entity.KernelKind](row.KernelID),
			DeviceModelID: row.DeviceModelID, Memory: row.Memory,
		}
		if _, ok := readableAgents[row.AgentID.Runtime()]; ok {
			d.Node = &session.ReceivedDeviceNode{
				AgentDeviceID: row.AgentDeviceID,
				Driver:        row.Driver, Pool: row.Pool, DeviceName: row.DeviceName, Attributes: row.Attributes,
			}
			if row.DeviceUuid.Valid {
				d.Node.DeviceUUID = &row.DeviceUuid.String
			}
		}
		out[d.KernelID] = append(out[d.KernelID], d)
	}
	return out, nil
}
