package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
)

// Info computes the resources of each resource group of ids from its alive, schedulable agents whose node
// label value, if any, it selects:
// capacity and used are their sums, free the capacity minus the used and maxPerNode the largest
// capacity minus used of one of them. Reserved slots are not subtracted. A resource group the
// acting user cannot read is in Failed, and so is an id that names no resource group (NotFound), which the gate does not refuse for a superadmin. A resource group with no such
// agent has empty lists. Devices counts the GPU devices of the same agents that are not gone
// (gpufit). All resource groups of ids are read by the first item, so the number of queries does
// not grow with them.
func (s *Store) Info(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.Info], error) {
	if err := resourcegroup.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.ResourceGroupID, resourcegroup.Info]{}, err
	}
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &infoRead{s: s, ids: ids})
}

// infoRead is the read of Info.
type infoRead struct {
	s   *Store
	ids []entity.ResourceGroupID
	// infos holds the resources of the ids that name a resource group, read once by the first item.
	infos map[entity.ResourceGroupID]*resourcegroup.Info
}

func (*infoRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: resourcegroup.InfoOperation(), Kind: rbac.BulkEntities}
}

func (*infoRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *infoRead) Items() []entity.ResourceGroupID { return r.ids }

func (*infoRead) Targets(id entity.ResourceGroupID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (r *infoRead) Read(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID) (resourcegroup.Info, error) {
	if r.infos == nil {
		infos, err := r.s.readInfos(ctx, tx, r.ids)
		if err != nil {
			return resourcegroup.Info{}, err
		}
		r.infos = infos
	}
	// The gate passes a superadmin and a monitor for an id that names no row.
	info, ok := r.infos[id]
	if !ok {
		return resourcegroup.Info{}, errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.NotFound)
	}
	return *info, nil
}

// readInfos computes the resources of the resource groups of ids that exist.
func (s *Store) readInfos(ctx context.Context, tx pgx.Tx, ids []entity.ResourceGroupID) (map[entity.ResourceGroupID]*resourcegroup.Info, error) {
	wrap := func(err error) error { return db.TranslateError(err, resourcegroup.Type(), errcode.Read) }
	raw := make([]uuid.UUID, len(ids))
	for i, v := range ids {
		raw[i] = v.UUID()
	}
	found, err := s.q.ExistingResourceGroups(ctx, tx, raw)
	if err != nil {
		return nil, wrap(err)
	}
	out := make(map[entity.ResourceGroupID]*resourcegroup.Info, len(found))
	for _, f := range found {
		id := entity.NewID[entity.ResourceGroupKind](f.UUID())
		out[id] = &resourcegroup.Info{
			ID:       id,
			Capacity: []resourcegroup.Slot{}, Used: []resourcegroup.Slot{},
			Free: []resourcegroup.Slot{}, MaxPerNode: []resourcegroup.Slot{},
			Devices: []resourcegroup.DeviceCount{},
		}
	}
	rows, err := s.q.ListResourceGroupSlots(ctx, tx, raw)
	if err != nil {
		return nil, wrap(err)
	}
	for _, row := range rows {
		info, ok := out[entity.NewID[entity.ResourceGroupKind](row.ResourceGroupID.UUID())]
		if !ok {
			continue
		}
		info.Used = append(info.Used, resourcegroup.Slot{Name: row.SlotName, Quantity: row.Used})
		info.Capacity = append(info.Capacity, resourcegroup.Slot{Name: row.SlotName, Quantity: row.Capacity})
		info.Free = append(info.Free, resourcegroup.Slot{Name: row.SlotName, Quantity: row.Free})
		info.MaxPerNode = append(info.MaxPerNode, resourcegroup.Slot{Name: row.SlotName, Quantity: row.MaxPerNode})
	}
	if err := s.countDevices(ctx, tx, raw, out); err != nil {
		return nil, err
	}
	return out, nil
}

// countDevices fills Devices of the resource groups of infos.
func (s *Store) countDevices(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, infos map[entity.ResourceGroupID]*resourcegroup.Info) error {
	rows, err := s.q.ListResourceGroupDeviceAgents(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), errcode.Read)
	}
	agents := make([]entity.AgentID, len(rows))
	groupOf := make(map[entity.AgentID]entity.ResourceGroupID, len(rows))
	for i, row := range rows {
		agents[i] = row.AgentID
		groupOf[row.AgentID] = entity.NewID[entity.ResourceGroupKind](row.ResourceGroupID.UUID())
	}
	read, err := s.devices.Agents(ctx, tx, agents)
	if err != nil {
		return err
	}
	nodes := map[entity.ResourceGroupID][]gpufit.Node{}
	for _, a := range read {
		group := groupOf[a.ID]
		nodes[group] = append(nodes[group], deviceNode(a))
	}
	for group, info := range infos {
		for _, c := range gpufit.Sum(nodes[group]) {
			info.Devices = append(info.Devices, resourcegroup.DeviceCount{
				DeviceModelID: c.Model, Memory: db.TrimDecimal(c.Memory.FloatString(6)), Total: c.Total, Free: c.Free,
			})
		}
	}
	return nil
}

// deviceNode counts the GPU of an agent.
func deviceNode(a devicecount.Agent) gpufit.Node {
	devices := make([]gpufit.Device, len(a.Devices))
	for i, d := range a.Devices {
		devices[i] = gpufit.Device(d)
	}
	holds := make([]gpufit.Hold, len(a.Holds))
	for i, h := range a.Holds {
		holds[i] = gpufit.Hold(h)
	}
	return gpufit.NewNode(a.ID, devices, holds)
}
