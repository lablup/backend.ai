package resourceslottypestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a resource slot type with its permission graph node in the public scope. The
// gate is the global CREATE. A slot name that exists is a conflict.
func (s *Store) Create(ctx context.Context, in resourceslottype.CreateInput) (resourceslottype.ResourceSlotType, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in resourceslottype.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourceslottype.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourceslottype.ResourceSlotType, error) {
	if err := w.in.Validate(); err != nil {
		return resourceslottype.ResourceSlotType{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, public: w.s.public})
}

func (createWrite) AuditTargets(v resourceslottype.ResourceSlotType) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a resource slot type, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ResourceSlotTypeID) (resourceslottype.ResourceSlotType, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each resource slot type of ids. One the acting user cannot read or that does
// not exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ResourceSlotTypeID) (query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays. The slot name and the slot type do
// not change.
func (s *Store) Update(ctx context.Context, id entity.ResourceSlotTypeID, in resourceslottype.UpdateInput) (resourceslottype.ResourceSlotType, error) {
	return standard.Update(ctx, s.std, s.rows, resourceslottype.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each resource slot type of items. An item that fails is in Failed
// and does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []resourceslottype.UpdateItem) (query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. A
// row that still names the slot type is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.ResourceSlotTypeID) (resourceslottype.ResourceSlotType, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ResourceSlotTypeID) (query.Partial[entity.ResourceSlotTypeID, resourceslottype.ResourceSlotType], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
