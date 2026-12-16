package deploymentrevisionpresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

type presetResult = query.Partial[entity.DeploymentPresetID, deploymentrevisionpreset.Preset]

// Create makes a preset with its slots, its values and its permission graph node in the public
// scope. The gate is the global CREATE. A taken name in the runtime variant is a conflict.
func (s *Store) Create(ctx context.Context, in deploymentrevisionpreset.CreateInput) (deploymentrevisionpreset.Preset, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in deploymentrevisionpreset.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: deploymentrevisionpreset.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deploymentrevisionpreset.Preset, error) {
	if err := w.in.Validate(); err != nil {
		return deploymentrevisionpreset.Preset{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, public: w.s.public})
}

func (createWrite) AuditTargets(v deploymentrevisionpreset.Preset) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a preset, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.DeploymentPresetID) (deploymentrevisionpreset.Preset, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each preset of ids. One the acting user cannot read or that does not exist is
// in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.DeploymentPresetID) (presetResult, error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays. The slots and the values that are
// sent replace the stored ones as a whole.
func (s *Store) Update(ctx context.Context, id entity.DeploymentPresetID, in deploymentrevisionpreset.UpdateInput) (deploymentrevisionpreset.Preset, error) {
	return standard.Update(ctx, s.std, s.rows, deploymentrevisionpreset.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each preset of items. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []deploymentrevisionpreset.UpdateItem) (presetResult, error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row, its slots and values and its graph node in the request, and returns
// the row as it was.
func (s *Store) Purge(ctx context.Context, id entity.DeploymentPresetID) (deploymentrevisionpreset.Preset, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.DeploymentPresetID) (presetResult, error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
