package metricpresetcategorystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a metric preset category with its permission graph node in the public scope. The
// gate is the global CREATE. A taken name is a conflict.
func (s *Store) Create(ctx context.Context, in metricpresetcategory.CreateInput) (metricpresetcategory.MetricPresetCategory, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in metricpresetcategory.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: metricpresetcategory.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (metricpresetcategory.MetricPresetCategory, error) {
	if err := w.in.Validate(); err != nil {
		return metricpresetcategory.MetricPresetCategory{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, public: w.s.public})
}

func (createWrite) AuditTargets(v metricpresetcategory.MetricPresetCategory) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a metric preset category, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.MetricPresetCategoryID) (metricpresetcategory.MetricPresetCategory, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each metric preset category of ids. One the acting user cannot read or that does
// not exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.MetricPresetCategoryID) (query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays and a null description is cleared.
func (s *Store) Update(ctx context.Context, id entity.MetricPresetCategoryID, in metricpresetcategory.UpdateInput) (metricpresetcategory.MetricPresetCategory, error) {
	return standard.Update(ctx, s.std, s.rows, metricpresetcategory.UpdateItem{ID: id, Input: in})
}

// Purge deletes the row and its graph node in the request, and returns the row as it was.
func (s *Store) Purge(ctx context.Context, id entity.MetricPresetCategoryID) (metricpresetcategory.MetricPresetCategory, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.MetricPresetCategoryID) (query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
