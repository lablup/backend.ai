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

// Info computes the resources of each resource group of ids from its alive, schedulable agents whose node
// label value, if any, it selects:
// capacity and used are their sums, free the capacity minus the used and maxPerNode the largest
// capacity minus used of one of them. Reserved slots are not subtracted. A resource group the
// acting user cannot read is in Failed, and so is an id that names no resource group (NotFound), which the gate does not refuse for a superadmin. A resource group with no such
// agent has empty lists.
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
	// existing is the ids that name a resource group, read once by the first item.
	existing map[uuid.UUID]struct{}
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
	// The gate passes a superadmin and a monitor for an id that names no row.
	if r.existing == nil {
		raw := make([]uuid.UUID, len(r.ids))
		for i, v := range r.ids {
			raw[i] = v.UUID()
		}
		found, err := r.s.q.ExistingResourceGroups(ctx, tx, raw)
		if err != nil {
			return resourcegroup.Info{}, db.TranslateError(err, resourcegroup.Type(), errcode.Read)
		}
		r.existing = make(map[uuid.UUID]struct{}, len(found))
		for _, f := range found {
			r.existing[f.UUID()] = struct{}{}
		}
	}
	if _, ok := r.existing[id.UUID()]; !ok {
		return resourcegroup.Info{}, errcode.NewEntity(resourcegroup.Type(), errcode.Read, errcode.NotFound)
	}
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
		info.Capacity = append(info.Capacity, resourcegroup.Slot{Name: s.SlotName, Quantity: s.Capacity})
		info.Free = append(info.Free, resourcegroup.Slot{Name: s.SlotName, Quantity: s.Free})
		info.MaxPerNode = append(info.MaxPerNode, resourcegroup.Slot{Name: s.SlotName, Quantity: s.MaxPerNode})
	}
	return info, nil
}
