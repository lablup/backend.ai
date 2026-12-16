package deploymentrevisionpresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// presetRows is the preset table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate, standard.Searchable and standard.Filler. The table has no
// state, so it has no soft delete, restore or purge request.
type presetRows struct {
	s *Store
}

func (presetRows) Type() entity.Type { return deploymentrevisionpreset.Type() }

func (presetRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               deploymentrevisionpreset.GetOperation(),
		Update:            deploymentrevisionpreset.UpdateOperation(),
		Purge:             deploymentrevisionpreset.PurgeOperation(),
		BulkGet:           deploymentrevisionpreset.BulkGetOperation(),
		PartialBulkUpdate: deploymentrevisionpreset.PartialBulkUpdateOperation(),
		PartialBulkPurge:  deploymentrevisionpreset.PartialBulkPurgeOperation(),
	}
}

func (presetRows) ValidateIDs(op errcode.Operation, ids []entity.DeploymentPresetID) error {
	return deploymentrevisionpreset.ValidateBulkIDs(op, ids)
}

func (r presetRows) Read(ctx context.Context, tx pgx.Tx, id entity.DeploymentPresetID, op errcode.Operation) (deploymentrevisionpreset.Preset, error) {
	got, err := r.s.q.GetDeploymentRevisionPreset(ctx, tx, id)
	if err != nil {
		return deploymentrevisionpreset.Preset{}, db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	return r.s.withChildren(ctx, tx, toPreset(got))
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r presetRows) Lock(ctx context.Context, tx pgx.Tx, id entity.DeploymentPresetID, op errcode.Operation) (deploymentrevisionpreset.Preset, error) {
	got, err := r.s.q.LockDeploymentRevisionPreset(ctx, tx, id)
	if err != nil {
		return deploymentrevisionpreset.Preset{}, db.TranslateError(err, deploymentrevisionpreset.Type(), op)
	}
	return r.s.withChildren(ctx, tx, toPreset(sqlgen.GetDeploymentRevisionPresetRow(got)))
}

func (r presetRows) PurgeRow(id entity.DeploymentPresetID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (presetRows) Updatable(deploymentrevisionpreset.Preset) error { return nil }

func (r presetRows) UpdateRow(id entity.DeploymentPresetID, in deploymentrevisionpreset.UpdateInput) row.Updater[deploymentrevisionpreset.Preset] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (presetRows) SearchOp() rbac.GlobalOp { return deploymentrevisionpreset.SearchOperation() }

func (r presetRows) Searcher() *search.Searcher[deploymentrevisionpreset.Preset] { return r.s.searcher }

func (r presetRows) SearchQuery(in deploymentrevisionpreset.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

// Fill reads the slots and the values of the presets of a page.
func (r presetRows) Fill(ctx context.Context, tx pgx.Tx, items []deploymentrevisionpreset.Preset) error {
	return r.s.fill(ctx, tx, items)
}
