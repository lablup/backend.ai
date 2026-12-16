package resourcepresetstore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// withSlots reads the slots of p.
func (s *Store) withSlots(ctx context.Context, tx pgx.Tx, p resourcepreset.ResourcePreset, op errcode.Operation) (resourcepreset.ResourcePreset, error) {
	list := []resourcepreset.ResourcePreset{p}
	if err := s.readSlots(ctx, tx, list, op); err != nil {
		return resourcepreset.ResourcePreset{}, err
	}
	return list[0], nil
}

// fillSlots reads the slots of the presets of a search page.
func (s *Store) fillSlots(ctx context.Context, tx pgx.Tx, items []resourcepreset.ResourcePreset) error {
	return s.readSlots(ctx, tx, items, errcode.Search)
}

// readSlots reads the slots of the presets of items in one statement and sets them in place.
func (s *Store) readSlots(ctx context.Context, tx pgx.Tx, items []resourcepreset.ResourcePreset, op errcode.Operation) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, p := range items {
		ids[i] = p.ID.UUID()
	}
	rows, err := s.q.ListPresetSlots(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, resourcepreset.Type(), op)
	}
	slots := make(map[entity.ResourcePresetID][]resourcepreset.Slot, len(items))
	for _, r := range rows {
		slots[r.ResourcePresetID] = append(slots[r.ResourcePresetID], resourcepreset.Slot{Name: r.SlotName, Quantity: r.Quantity})
	}
	for i := range items {
		items[i].ResourceSlots = []resourcepreset.Slot{}
		if l, ok := slots[items[i].ID]; ok {
			items[i].ResourceSlots = l
		}
	}
	return nil
}

// slotWrite is the slots of a preset a write sets, and the operation it fails as.
type slotWrite struct {
	id    entity.ResourcePresetID
	slots []resourcepreset.Slot
	op    errcode.Operation
}

// writeSlots replaces the slots of the preset with slots. A slot name no resource slot type
// has is invalid input.
func (s *Store) writeSlots(ctx context.Context, tx pgx.Tx, w slotWrite) error {
	id, slots, op := w.id, w.slots, w.op
	if err := s.q.DeletePresetSlots(ctx, tx, id); err != nil {
		return db.TranslateError(err, resourcepreset.Type(), op)
	}
	if len(slots) == 0 {
		return nil
	}
	type item struct {
		SlotName string `json:"slot_name"`
		Quantity string `json:"quantity"`
	}
	items := make([]item, len(slots))
	names := make([]string, len(slots))
	for i, sl := range slots {
		items[i], names[i] = item{SlotName: sl.Name, Quantity: sl.Quantity}, sl.Name
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return errcode.NewEntity(resourcepreset.Type(), op, errcode.Internal).Wrap(err)
	}
	n, err := s.q.InsertPresetSlots(ctx, tx, sqlgen.InsertPresetSlotsParams{ResourcePresetID: id.UUID(), Slots: raw})
	if err != nil {
		return db.TranslateError(err, resourcepreset.Type(), op)
	}
	if int(n) == len(slots) {
		return nil
	}
	unknown, err := s.q.UnknownSlotNames(ctx, tx, names)
	if err != nil {
		return db.TranslateError(err, resourcepreset.Type(), op)
	}
	if len(unknown) > 0 {
		return resourcepreset.UnknownSlot(op, unknown[0])
	}
	return errcode.NewEntity(resourcepreset.Type(), op, errcode.Internal).WithMsg("a slot of the preset was not written")
}

// createSpec is the row.EntityCreator of a resource preset: the row, its slots and its node,
// created in the resource group, or in the public scope for a preset of no group.
type createSpec struct {
	s  *Store
	in resourcepreset.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (resourcepreset.ResourcePreset, error) {
	p := sqlgen.CreateResourcePresetParams{Name: c.in.Name, ResourceGroupID: c.in.ResourceGroupID}
	if c.in.SharedMemory != nil {
		p.SharedMemory = pgtype.Int8{Int64: *c.in.SharedMemory, Valid: true}
	}
	created, err := c.s.q.CreateResourcePreset(ctx, tx, p)
	if err != nil {
		return resourcepreset.ResourcePreset{}, db.TranslateError(err, resourcepreset.Type(), errcode.Create)
	}
	if err := c.s.writeSlots(ctx, tx, slotWrite{id: created.ID, slots: c.in.ResourceSlots, op: errcode.Create}); err != nil {
		return resourcepreset.ResourcePreset{}, err
	}
	return c.s.withSlots(ctx, tx, toResourcePreset(created), errcode.Create)
}

func (createSpec) Target(p resourcepreset.ResourcePreset) entity.RuntimeID { return p.ID.Runtime() }

func (c createSpec) CreatedIn(resourcepreset.ResourcePreset) []entity.RuntimeID {
	if c.in.ResourceGroupID != nil {
		return []entity.RuntimeID{c.in.ResourceGroupID.Runtime()}
	}
	return []entity.RuntimeID{c.s.public}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. The slots are replaced as a whole.
type updateSpec struct {
	s  *Store
	id entity.ResourcePresetID
	in resourcepreset.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[resourcepreset.ResourcePreset], error) {
	in := u.in
	p := sqlgen.UpdateResourcePresetParams{ID: u.id, ClearSharedMemory: in.SharedMemory.IsNull()}
	if in.Name != nil {
		p.Name = pgtype.Text{String: *in.Name, Valid: true}
	}
	if v, ok := in.SharedMemory.Get(); ok {
		p.SharedMemory = pgtype.Int8{Int64: v, Valid: true}
	}
	r, found, err := db.Optional(u.s.q.UpdateResourcePreset(ctx, tx, p))
	if err != nil {
		return row.Updated[resourcepreset.ResourcePreset]{}, db.TranslateError(err, resourcepreset.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[resourcepreset.ResourcePreset]{}, nil
	}
	if slots, ok := in.ResourceSlots.Get(); ok {
		if err := u.s.writeSlots(ctx, tx, slotWrite{id: u.id, slots: slots, op: errcode.Update}); err != nil {
			return row.Updated[resourcepreset.ResourcePreset]{}, err
		}
	}
	v, err := u.s.withSlots(ctx, tx, toResourcePreset(r), errcode.Update)
	if err != nil {
		return row.Updated[resourcepreset.ResourcePreset]{}, err
	}
	return row.Updated[resourcepreset.ResourcePreset]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a resource preset. Its slots go with it.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ResourcePresetID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteResourcePreset(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, resourcepreset.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }

// scanner reads a row of resource_presets. The slots come from fillSlots.
type scanner struct{}

func (scanner) Scan(r search.Row) (resourcepreset.ResourcePreset, error) {
	var p resourcepreset.ResourcePreset
	if err := r.Scan(&p.ID, &p.Name, &p.SharedMemory, &p.ResourceGroupID, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return resourcepreset.ResourcePreset{}, err
	}
	p.ResourceSlots = []resourcepreset.Slot{}
	return p, nil
}
