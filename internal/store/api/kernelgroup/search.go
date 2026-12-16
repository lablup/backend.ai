package kernelgroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// owned is the gate of a read under one kernel group: the READ of its session. It reads the
// session before the gate.
type owned struct {
	s      *Store
	id     entity.KernelGroupID
	action string
}

func (o owned) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: kernelgroup.SearchOperation(o.action)}
}

func (o owned) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	sid, err := o.s.q.GetKernelGroupOwner(ctx, tx, o.id.UUID())
	if err != nil {
		return nil, db.TranslateError(err, kernelgroup.Type(), errcode.Search)
	}
	return []entity.RuntimeID{sid.Runtime()}, nil
}

func (owned) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (o owned) scope() []entity.RuntimeID {
	return []entity.RuntimeID{{Type: kernelgroup.Type(), UUID: o.id.UUID()}}
}

// SearchEnvirons reads one page of the environment variables of a kernel group. The caller
// needs the READ of the session of the kernel group. A read records no audit entry.
func (s *Store) SearchEnvirons(ctx context.Context, id entity.KernelGroupID, in kernelgroup.EnvironSearchInput) (query.Result[kernelgroup.Environ], error) {
	return pipeline.Read(ctx, s.env, environRead{owned: owned{s: s, id: id, action: kernelgroup.ActionSearchEnvirons}, in: in})
}

type environRead struct {
	owned
	in kernelgroup.EnvironSearchInput
}

func (r environRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[kernelgroup.Environ], error) {
	s := r.s
	order, err := search.Resolve(s.environSpec, s.environOrders, r.in.Order)
	if err != nil {
		return query.Result[kernelgroup.Environ]{}, err
	}
	ids, err := s.environSearcher.Scoped(ctx, tx, r.scope(), search.Query{
		Where: environCond(r.in.Filter), Order: order, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.KernelGroupEnvironID},
	})
	if err != nil {
		return query.Result[kernelgroup.Environ]{}, err
	}
	out := query.Result[kernelgroup.Environ]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	rows, err := s.q.ListEnvironsByID(ctx, tx, ids.Items)
	if err != nil {
		return out, db.TranslateError(err, kernelgroup.Type(), errcode.Search)
	}
	byID := make(map[uuid.UUID]kernelgroup.Environ, len(rows))
	for _, row := range rows {
		byID[row.ID] = kernelgroup.Environ{ID: row.ID, KernelGroupID: entity.NewFieldID[entity.KernelGroupKind](row.KernelGroupID), Key: row.Key, Value: row.Value}
	}
	out.Items = inOrder(ids.Items, byID)
	return out, nil
}

func environCond(f kernelgroup.EnvironFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, rawIDCond(schema.KernelGroupEnvironID, *f.ID))
	}
	if f.Key != nil {
		cs = append(cs, search.Match(schema.KernelGroupEnvironKey, *f.Key))
	}
	return search.And(cs...)
}

// SearchResourceSlots reads one page of the resource slots of a kernel group. The caller
// needs the READ of the session of the kernel group. A read records no audit entry.
func (s *Store) SearchResourceSlots(ctx context.Context, id entity.KernelGroupID, in kernelgroup.ResourceSlotSearchInput) (query.Result[kernelgroup.ResourceSlot], error) {
	return pipeline.Read(ctx, s.env, slotRead{owned: owned{s: s, id: id, action: kernelgroup.ActionSearchResourceSlots}, in: in})
}

type slotRead struct {
	owned
	in kernelgroup.ResourceSlotSearchInput
}

func (r slotRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[kernelgroup.ResourceSlot], error) {
	s := r.s
	order, err := search.Resolve(s.slotSpec, s.slotOrders, r.in.Order)
	if err != nil {
		return query.Result[kernelgroup.ResourceSlot]{}, err
	}
	where, err := s.slotCond(ctx, tx, r.in.Filter)
	if err != nil {
		return query.Result[kernelgroup.ResourceSlot]{}, err
	}
	ids, err := s.slotSearcher.Scoped(ctx, tx, r.scope(), search.Query{
		Where: where, Order: order, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.KernelGroupResourceSlotsID},
	})
	if err != nil {
		return query.Result[kernelgroup.ResourceSlot]{}, err
	}
	out := query.Result[kernelgroup.ResourceSlot]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	rows, err := s.q.ListResourceSlotsByID(ctx, tx, ids.Items)
	if err != nil {
		return out, db.TranslateError(err, kernelgroup.Type(), errcode.Search)
	}
	byID := make(map[uuid.UUID]kernelgroup.ResourceSlot, len(rows))
	for _, row := range rows {
		byID[row.ID] = kernelgroup.ResourceSlot{
			ID: row.ID, KernelGroupID: entity.NewFieldID[entity.KernelGroupKind](row.KernelGroupID), SlotName: row.SlotName, Quantity: row.Quantity,
		}
	}
	out.Items = inOrder(ids.Items, byID)
	return out, nil
}

// slotCond turns a filter into a condition. The slot name filter is read into the slot types
// it selects first, so it takes every string operator.
func (s *Store) slotCond(ctx context.Context, tx pgx.Tx, f kernelgroup.ResourceSlotFilter) (search.Cond, error) {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, rawIDCond(schema.KernelGroupResourceSlotsID, *f.ID))
	}
	if f.Quantity != nil {
		cs = append(cs, search.Numeric(schema.KernelGroupResourceSlotsQuantity, *f.Quantity))
	}
	if f.SlotName != nil {
		page := query.Page{Limit: new(slotTypeLimit)}
		ids, err := s.slotTypeSearcher.Global(ctx, tx, search.Query{
			Where: search.Match(schema.ResourceSlotTypesSlotName, *f.SlotName), Page: page, Skip: query.Skip{Total: true},
			Columns: []schema.AnyCol{schema.ResourceSlotTypesID},
		})
		if err != nil {
			return search.Cond{}, err
		}
		if ids.HasNext {
			return search.Cond{}, errcode.NewEntity(kernelgroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg("the slot name filter selects too many slot types")
		}
		cs = append(cs, search.In(schema.KernelGroupResourceSlotsResourceSlotTypeID, ids.Items))
	}
	return search.And(cs...), nil
}

// slotTypeLimit is the page size that reads every slot type: the search limit of a Spec.
const slotTypeLimit = search.DefaultMaxLimit

// SearchVFolderMounts reads one page of the virtual folder mounts of a kernel group, in the
// order of the mount destination. The caller needs the READ of the session of the kernel group.
// A read records no audit entry.
func (s *Store) SearchVFolderMounts(ctx context.Context, id entity.KernelGroupID, in kernelgroup.VFolderMountSearchInput) (query.Result[kernelgroup.VFolderMount], error) {
	return pipeline.Read(ctx, s.env, mountRead{owned: owned{s: s, id: id, action: kernelgroup.ActionSearchVFolderMounts}, in: in})
}

type mountRead struct {
	owned
	in kernelgroup.VFolderMountSearchInput
}

func (r mountRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[kernelgroup.VFolderMount], error) {
	s := r.s
	order, err := search.Resolve(s.mountSpec, s.mountOrders, []query.Order[mountOrderField]{{Field: mountOrderDestination}})
	if err != nil {
		return query.Result[kernelgroup.VFolderMount]{}, err
	}
	ids, err := s.mountSearcher.Scoped(ctx, tx, r.scope(), search.Query{
		Where: mountCond(r.in.Filter), Order: order, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.KernelGroupVfolderMountsID},
	})
	if err != nil {
		return query.Result[kernelgroup.VFolderMount]{}, err
	}
	out := query.Result[kernelgroup.VFolderMount]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	rows, err := s.q.ListVFolderMountsByID(ctx, tx, ids.Items)
	if err != nil {
		return out, db.TranslateError(err, kernelgroup.Type(), errcode.Search)
	}
	byID := make(map[uuid.UUID]kernelgroup.VFolderMount, len(rows))
	for _, row := range rows {
		byID[row.ID] = kernelgroup.VFolderMount{
			ID: row.ID, KernelGroupID: entity.NewFieldID[entity.KernelGroupKind](row.KernelGroupID), VFolderID: row.VfolderID,
			Subpath: row.Subpath, MountDestination: row.MountDestination, Permission: row.MountPerm,
		}
	}
	out.Items = inOrder(ids.Items, byID)
	return out, nil
}

func mountCond(f kernelgroup.VFolderMountFilter) search.Cond {
	var cs []search.Cond
	if f.VFolderID != nil {
		cs = append(cs, typedIDCond(schema.KernelGroupVfolderMountsVfolderID, *f.VFolderID))
	}
	if f.MountDestination != nil {
		cs = append(cs, search.Match(schema.KernelGroupVfolderMountsMountDestination, *f.MountDestination))
	}
	return search.And(cs...)
}

// inOrder returns the rows of byID in the order of ids. A row that vanished between the two
// reads is left out.
func inOrder[T any](ids []uuid.UUID, byID map[uuid.UUID]T) []T {
	out := make([]T, 0, len(ids))
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			out = append(out, v)
		}
	}
	return out
}

// rawIDCond turns a UUID filter on a uuid column into a condition.
func rawIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	return uuidCond(f, func(id uuid.UUID) search.Cond { return search.Eq(col, id) })
}

// typedIDCond turns a UUID filter on a typed id column into a condition.
func typedIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	return uuidCond(f, func(id uuid.UUID) search.Cond { return search.Eq(col, entity.NewID[K](id)) })
}

func uuidCond(f query.UUIDFilter, eq func(uuid.UUID) search.Cond) search.Cond {
	many := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = eq(id)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(many(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(many(f.NotIn)...)))
	}
	return search.And(cs...)
}
