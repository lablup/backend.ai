package resourceslottypestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/resourceslottype/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// slotTypeRows is the resource_slot_types table as the standard operations see it:
// standard.Rows, standard.Immediate, standard.Edit and standard.Searchable. The table has no
// state, so it has no soft delete, restore or purge request.
type slotTypeRows struct {
	s *Store
}

func (slotTypeRows) Type() entity.Type { return resourceslottype.Type() }

func (slotTypeRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               resourceslottype.GetOperation(),
		Update:            resourceslottype.UpdateOperation(),
		Purge:             resourceslottype.PurgeOperation(),
		BulkGet:           resourceslottype.BulkGetOperation(),
		PartialBulkUpdate: resourceslottype.PartialBulkUpdateOperation(),
		PartialBulkPurge:  resourceslottype.PartialBulkPurgeOperation(),
	}
}

func (slotTypeRows) ValidateIDs(op errcode.Operation, ids []entity.ResourceSlotTypeID) error {
	return resourceslottype.ValidateBulkIDs(op, ids)
}

func (r slotTypeRows) Read(ctx context.Context, tx pgx.Tx, id entity.ResourceSlotTypeID, op errcode.Operation) (resourceslottype.ResourceSlotType, error) {
	got, err := r.s.q.GetResourceSlotType(ctx, tx, id)
	if err != nil {
		return resourceslottype.ResourceSlotType{}, db.TranslateError(err, resourceslottype.Type(), op)
	}
	return toSlotType(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r slotTypeRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ResourceSlotTypeID, op errcode.Operation) (resourceslottype.ResourceSlotType, error) {
	got, err := r.s.q.LockResourceSlotType(ctx, tx, id)
	if err != nil {
		return resourceslottype.ResourceSlotType{}, db.TranslateError(err, resourceslottype.Type(), op)
	}
	return toSlotType(sqlgen.GetResourceSlotTypeRow(got)), nil
}

func (r slotTypeRows) PurgeRow(id entity.ResourceSlotTypeID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (slotTypeRows) Updatable(resourceslottype.ResourceSlotType) error { return nil }

func (r slotTypeRows) UpdateRow(id entity.ResourceSlotTypeID, in resourceslottype.UpdateInput) row.Updater[resourceslottype.ResourceSlotType] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (slotTypeRows) SearchOp() rbac.GlobalOp { return resourceslottype.SearchOperation() }

func (r slotTypeRows) Searcher() *search.Searcher[resourceslottype.ResourceSlotType] {
	return r.s.searcher
}

func (r slotTypeRows) SearchQuery(in resourceslottype.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}
