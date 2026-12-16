package resourcepresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a resource preset with its slots and its permission graph node. A preset of a
// resource group is created in the group and needs the CREATE in the group; a preset of no
// resource group is created in the public scope and needs the global CREATE. A name the group
// (or no group) has already is a conflict, and a slot name no resource slot type has is
// invalid input.
func (s *Store) Create(ctx context.Context, in resourcepreset.CreateInput) (resourcepreset.ResourcePreset, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the preset it made.
type createWrite struct {
	s  *Store
	in resourcepreset.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return createRequirement(w.in.ResourceGroupID)
}

// createRequirement is the gate of a preset created in group, or in no group when it is nil.
func createRequirement(group *entity.ResourceGroupID) rbac.Requirement {
	if group == nil {
		return rbac.GlobalRequirement{Op: resourcepreset.CreateOperation()}
	}
	return rbac.ScopeRequirement{Op: resourcepreset.CreateInGroupOperation(), Scopes: []entity.RuntimeID{group.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcepreset.ResourcePreset, error) {
	if err := w.in.Validate(); err != nil {
		return resourcepreset.ResourcePreset{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec(w))
}

func (createWrite) AuditTargets(p resourcepreset.ResourcePreset) []entity.RuntimeID {
	return []entity.RuntimeID{p.ID.Runtime()}
}

// Get returns a resource preset, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ResourcePresetID) (resourcepreset.ResourcePreset, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each resource preset of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ResourcePresetID) (query.Partial[entity.ResourcePresetID, resourcepreset.ResourcePreset], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays, the slots are replaced as a whole
// and a null shared memory is cleared. A name the resource group has already is a conflict.
func (s *Store) Update(ctx context.Context, id entity.ResourcePresetID, in resourcepreset.UpdateInput) (resourcepreset.ResourcePreset, error) {
	return standard.Update(ctx, s.std, s.rows, resourcepreset.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each resource preset of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []resourcepreset.UpdateItem) (query.Partial[entity.ResourcePresetID, resourcepreset.ResourcePreset], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Move changes the resource group of a preset, or makes it a preset of no group, and moves its
// owner scope with it in the same transaction. It needs the UPDATE of the preset and the
// CREATE in the new group (the global CREATE for no group). A name the new group has already is
// a conflict. A preset already in the group is returned as it is.
func (s *Store) Move(ctx context.Context, in resourcepreset.MoveInput) (resourcepreset.ResourcePreset, error) {
	return pipeline.Write(ctx, s.std.Pipeline, moveWrite{s: s, in: in})
}

// moveWrite is the write of Move.
type moveWrite struct {
	s  *Store
	in resourcepreset.MoveInput
}

func (w moveWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: resourcepreset.MoveOperation(), ID: w.in.ID.Runtime()}
}

// References is the CREATE in the new group, or the global CREATE for no group.
func (w moveWrite) References() []rbac.Requirement {
	return []rbac.Requirement{createRequirement(w.in.ResourceGroupID)}
}

func (w moveWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcepreset.ResourcePreset, error) {
	s := w.s
	cur, err := s.rows.Lock(ctx, tx, w.in.ID, errcode.Update)
	if err != nil {
		return resourcepreset.ResourcePreset{}, err
	}
	from, to := s.public, s.public
	if cur.ResourceGroupID != nil {
		from = cur.ResourceGroupID.Runtime()
	}
	if w.in.ResourceGroupID != nil {
		to = w.in.ResourceGroupID.Runtime()
	}
	if from == to {
		return cur, nil
	}
	moved, err := s.q.MoveResourcePreset(ctx, tx, sqlgen.MoveResourcePresetParams{ID: w.in.ID, ResourceGroupID: w.in.ResourceGroupID})
	if err != nil {
		return resourcepreset.ResourcePreset{}, db.TranslateError(err, resourcepreset.Type(), errcode.Update)
	}
	if err := s.graph.Transfer(ctx, tx, w.in.ID.Runtime(), graph.Move{From: []entity.RuntimeID{from}, To: []entity.RuntimeID{to}}); err != nil {
		return resourcepreset.ResourcePreset{}, err
	}
	out := toResourcePreset(moved)
	out.ResourceSlots = cur.ResourceSlots
	return out, nil
}

// Purge deletes a resource preset at once and returns it as it was. Its slots go with it.
func (s *Store) Purge(ctx context.Context, id entity.ResourcePresetID) (resourcepreset.ResourcePreset, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each resource preset of ids, each in its own savepoint. An item that
// fails is in Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ResourcePresetID) (query.Partial[entity.ResourcePresetID, resourcepreset.ResourcePreset], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
