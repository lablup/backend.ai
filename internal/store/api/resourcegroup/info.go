package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Info computes the resources of each resource group of ids from its alive agents: capacity is
// the sum of the schedulable agents, used the sum of every agent, free the capacity minus the
// used of the schedulable agents and maxPerNode the largest capacity minus used of one
// schedulable agent. Reserved slots are not subtracted. A slot only unschedulable agents have is
// in used only. A resource group the acting user cannot read or that does not exist is in
// Failed. A resource group with no alive agent has empty lists.
func (s *Store) Info(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.Info], error) {
	if err := resourcegroup.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.ResourceGroupID, resourcegroup.Info]{}, err
	}
	return pipeline.ReadBulk(ctx, s.std.Pipeline, infoRead{s: s, ids: ids})
}

// infoRead is the read of Info.
type infoRead struct {
	s   *Store
	ids []entity.ResourceGroupID
}

func (infoRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: resourcegroup.InfoOperation(), Kind: rbac.BulkEntities}
}

func (infoRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r infoRead) Items() []entity.ResourceGroupID { return r.ids }

func (infoRead) Targets(id entity.ResourceGroupID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (r infoRead) Read(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID) (resourcegroup.Info, error) {
	rows, err := r.s.q.ListResourceGroupSlots(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return resourcegroup.Info{}, db.TranslateError(err, resourcegroup.Type(), errcode.Read)
	}
	info := resourcegroup.Info{
		ID:       id,
		Capacity: []resourcegroup.Slot{}, Used: []resourcegroup.Slot{},
		Free: []resourcegroup.Slot{}, MaxPerNode: []resourcegroup.Slot{},
	}
	for _, s := range rows {
		info.Used = append(info.Used, resourcegroup.Slot{Name: s.SlotName, Quantity: s.Used})
		if s.SchedulableAgents == 0 {
			continue
		}
		info.Capacity = append(info.Capacity, resourcegroup.Slot{Name: s.SlotName, Quantity: s.Capacity})
		info.Free = append(info.Free, resourcegroup.Slot{Name: s.SlotName, Quantity: s.Free})
		info.MaxPerNode = append(info.MaxPerNode, resourcegroup.Slot{Name: s.SlotName, Quantity: s.MaxPerNode})
	}
	return info, nil
}
