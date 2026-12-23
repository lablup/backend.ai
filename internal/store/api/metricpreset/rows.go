package metricpresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/metricpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// metricPresetRows is the metric preset table as the standard operations see it:
// standard.Rows, standard.Edit and standard.PublicSearchable. The table has no state, so it has no
// soft delete, restore or purge request.
type metricPresetRows struct {
	s *Store
}

func (metricPresetRows) Type() entity.Type { return metricpreset.Type() }

func (metricPresetRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               metricpreset.GetOperation(),
		BulkGet:           metricpreset.BulkGetOperation(),
		Update:            metricpreset.UpdateOperation(),
		Purge:             metricpreset.PurgeOperation(),
		PartialBulkUpdate: metricpreset.PartialBulkUpdateOperation(),
		PartialBulkPurge:  metricpreset.PartialBulkPurgeOperation(),
	}
}

func (metricPresetRows) ValidateIDs(op errcode.Operation, ids []entity.MetricPresetID) error {
	return metricpreset.ValidateBulkIDs(op, ids)
}

func (r metricPresetRows) Read(ctx context.Context, tx pgx.Tx, id entity.MetricPresetID, op errcode.Operation) (metricpreset.MetricPreset, error) {
	got, err := r.s.q.GetMetricPreset(ctx, tx, id)
	if err != nil {
		return metricpreset.MetricPreset{}, db.TranslateError(err, metricpreset.Type(), op)
	}
	return toMetricPreset(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r metricPresetRows) Lock(ctx context.Context, tx pgx.Tx, id entity.MetricPresetID, op errcode.Operation) (metricpreset.MetricPreset, error) {
	got, err := r.s.q.LockMetricPreset(ctx, tx, id)
	if err != nil {
		return metricpreset.MetricPreset{}, db.TranslateError(err, metricpreset.Type(), op)
	}
	return toMetricPreset(sqlgen.GetMetricPresetRow(got)), nil
}

func (r metricPresetRows) PurgeRow(id entity.MetricPresetID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (metricPresetRows) Updatable(metricpreset.MetricPreset) error { return nil }

func (r metricPresetRows) UpdateRow(id entity.MetricPresetID, in metricpreset.UpdateInput) row.Updater[metricpreset.MetricPreset] {
	return updateSpec{s: r.s, q: r.s.q, id: id, in: in}
}

func (metricPresetRows) SearchOp() rbac.GlobalOp { return metricpreset.SearchOperation() }

func (r metricPresetRows) Searcher() *search.Searcher[metricpreset.MetricPreset] {
	return r.s.searcher
}

func (r metricPresetRows) SearchQuery(in metricpreset.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (metricPresetRows) PublicSearchOp() rbac.Operation { return metricpreset.PublicSearchOperation() }
