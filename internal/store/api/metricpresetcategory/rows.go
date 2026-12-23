package metricpresetcategorystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// metricPresetCategoryRows is the metric preset category table as the standard operations see it:
// standard.Rows, standard.Edit and standard.PublicSearchable. The table has no state, so it has no
// soft delete, restore or purge request.
type metricPresetCategoryRows struct {
	s *Store
}

func (metricPresetCategoryRows) Type() entity.Type { return metricpresetcategory.Type() }

func (metricPresetCategoryRows) Ops() standard.Ops {
	return standard.Ops{
		Get:              metricpresetcategory.GetOperation(),
		BulkGet:          metricpresetcategory.BulkGetOperation(),
		Update:           metricpresetcategory.UpdateOperation(),
		Purge:            metricpresetcategory.PurgeOperation(),
		PartialBulkPurge: metricpresetcategory.PartialBulkPurgeOperation(),
	}
}

func (metricPresetCategoryRows) ValidateIDs(op errcode.Operation, ids []entity.MetricPresetCategoryID) error {
	return metricpresetcategory.ValidateBulkIDs(op, ids)
}

func (r metricPresetCategoryRows) Read(ctx context.Context, tx pgx.Tx, id entity.MetricPresetCategoryID, op errcode.Operation) (metricpresetcategory.MetricPresetCategory, error) {
	got, err := r.s.q.GetMetricPresetCategory(ctx, tx, id)
	if err != nil {
		return metricpresetcategory.MetricPresetCategory{}, db.TranslateError(err, metricpresetcategory.Type(), op)
	}
	return toMetricPresetCategory(got), nil
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r metricPresetCategoryRows) Lock(ctx context.Context, tx pgx.Tx, id entity.MetricPresetCategoryID, op errcode.Operation) (metricpresetcategory.MetricPresetCategory, error) {
	got, err := r.s.q.LockMetricPresetCategory(ctx, tx, id)
	if err != nil {
		return metricpresetcategory.MetricPresetCategory{}, db.TranslateError(err, metricpresetcategory.Type(), op)
	}
	return toMetricPresetCategory(got), nil
}

func (r metricPresetCategoryRows) PurgeRow(id entity.MetricPresetCategoryID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (metricPresetCategoryRows) Updatable(metricpresetcategory.MetricPresetCategory) error {
	return nil
}

func (r metricPresetCategoryRows) UpdateRow(id entity.MetricPresetCategoryID, in metricpresetcategory.UpdateInput) row.Updater[metricpresetcategory.MetricPresetCategory] {
	return updateSpec{q: r.s.q, id: id, in: in}
}

func (metricPresetCategoryRows) SearchOp() rbac.GlobalOp {
	return metricpresetcategory.SearchOperation()
}

func (r metricPresetCategoryRows) Searcher() *search.Searcher[metricpresetcategory.MetricPresetCategory] {
	return r.s.searcher
}

func (r metricPresetCategoryRows) SearchQuery(in metricpresetcategory.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (metricPresetCategoryRows) PublicSearchOp() rbac.Operation {
	return metricpresetcategory.PublicSearchOperation()
}
