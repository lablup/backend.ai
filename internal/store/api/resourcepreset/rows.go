package resourcepresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/resourcepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// resourcePresetRows is the resource_presets table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Searchable, standard.Filler and standard.Immediate.
type resourcePresetRows struct {
	s *Store
}

func (resourcePresetRows) Type() entity.Type { return resourcepreset.Type() }

func (resourcePresetRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               resourcepreset.GetOperation(),
		Update:            resourcepreset.UpdateOperation(),
		Purge:             resourcepreset.PurgeOperation(),
		BulkGet:           resourcepreset.BulkGetOperation(),
		PartialBulkUpdate: resourcepreset.PartialBulkUpdateOperation(),
		PartialBulkPurge:  resourcepreset.PartialBulkPurgeOperation(),
	}
}

func (resourcePresetRows) ValidateIDs(op errcode.Operation, ids []entity.ResourcePresetID) error {
	return resourcepreset.ValidateBulkIDs(op, ids)
}

func (r resourcePresetRows) Read(ctx context.Context, tx pgx.Tx, id entity.ResourcePresetID, op errcode.Operation) (resourcepreset.ResourcePreset, error) {
	got, err := r.s.q.GetResourcePreset(ctx, tx, id)
	if err != nil {
		return resourcepreset.ResourcePreset{}, db.TranslateError(err, resourcepreset.Type(), op)
	}
	return r.s.withSlots(ctx, tx, toResourcePreset(got), op)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r resourcePresetRows) Lock(ctx context.Context, tx pgx.Tx, id entity.ResourcePresetID, op errcode.Operation) (resourcepreset.ResourcePreset, error) {
	got, err := r.s.q.LockResourcePreset(ctx, tx, id)
	if err != nil {
		return resourcepreset.ResourcePreset{}, db.TranslateError(err, resourcepreset.Type(), op)
	}
	return r.s.withSlots(ctx, tx, toResourcePreset(got), op)
}

func (r resourcePresetRows) PurgeRow(id entity.ResourcePresetID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (resourcePresetRows) Updatable(resourcepreset.ResourcePreset) error { return nil }

func (r resourcePresetRows) UpdateRow(id entity.ResourcePresetID, in resourcepreset.UpdateInput) row.Updater[resourcepreset.ResourcePreset] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (resourcePresetRows) SearchOp() rbac.GlobalOp { return resourcepreset.SearchOperation() }

func (r resourcePresetRows) Searcher() *search.Searcher[resourcepreset.ResourcePreset] {
	return r.s.searcher
}

func (r resourcePresetRows) SearchQuery(in resourcepreset.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill reads the slots of the presets of a page in one statement.
func (r resourcePresetRows) Fill(ctx context.Context, tx pgx.Tx, items []resourcepreset.ResourcePreset) error {
	return r.s.fillSlots(ctx, tx, items)
}

// toResourcePreset converts a row of a query. The slots come from withSlots and fillSlots.
func toResourcePreset(r sqlgen.ResourcePreset) resourcepreset.ResourcePreset {
	p := resourcepreset.ResourcePreset{
		ID:              r.ID,
		Name:            r.Name,
		ResourceSlots:   []resourcepreset.Slot{},
		ResourceGroupID: r.ResourceGroupID,
		CreatedAt:       r.CreatedAt.Time,
		UpdatedAt:       r.UpdatedAt.Time,
	}
	if r.SharedMemory.Valid {
		v := r.SharedMemory.Int64
		p.SharedMemory = &v
	}
	return p
}
