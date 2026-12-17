package sessionstore

import (
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// kernelGroupRelation registers a relation of the kernel groups of a session: the rows of the
// table of join, a column that holds the id of a kernel group, under the kernel groups of the
// session. Two steps: the kernel groups of the session, then their rows.
func kernelGroupRelation[F any](cond func(F) search.Cond, join schema.AnyCol) search.Relation[F] {
	return search.NewRelation(cond,
		search.Link{Child: schema.KernelGroupsSessionID, Parent: schema.SessionsID},
		search.Link{Child: join, Parent: schema.KernelGroupsID},
	)
}

// kernelGroupEnvironCond is the condition of a filter on an environment variable of a kernel group.
func kernelGroupEnvironCond(f session.KernelGroupEnvironFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, plainUUIDCond(schema.KernelGroupEnvironID, *f.ID, false))
	}
	if f.Key != nil {
		cs = append(cs, search.Match(schema.KernelGroupEnvironKey, *f.Key))
	}
	return search.And(cs...)
}

// kernelGroupSlotCond is the condition of a filter on a resource slot of a kernel group. The slot
// name is the name of the slot type the row refers to.
func kernelGroupSlotCond(f session.KernelGroupResourceSlotFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, plainUUIDCond(schema.KernelGroupResourceSlotsID, *f.ID, false))
	}
	if f.Quantity != nil {
		cs = append(cs, search.Numeric(schema.KernelGroupResourceSlotsQuantity, *f.Quantity))
	}
	if f.SlotName != nil {
		cs = append(cs, search.Reach([]search.Link{
			{Child: schema.ResourceSlotTypesID, Parent: schema.KernelGroupResourceSlotsResourceSlotTypeID},
		}, search.Match(schema.ResourceSlotTypesSlotName, *f.SlotName)))
	}
	return search.And(cs...)
}
