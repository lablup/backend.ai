package metricpresetcategorystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Create makes a metric preset category. The gate is the global CREATE, so a superadmin only. A
// taken name is a conflict.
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
	return createSpec{q: w.s.q, in: w.in}.Insert(ctx, tx)
}

func (createWrite) AuditTargets(v metricpresetcategory.MetricPresetCategory) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a metric preset category, read from the primary. Every signed-in user reads it, and
// a read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.MetricPresetCategoryID) (metricpresetcategory.MetricPresetCategory, error) {
	return pipeline.ReadSignedIn(ctx, s.std.Pipeline, getRead{s: s, id: id})
}

// getRead is the read of Get.
type getRead struct {
	s  *Store
	id entity.MetricPresetCategoryID
}

func (getRead) Operation() rbac.Operation { return metricpresetcategory.GetOperation() }

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx) (metricpresetcategory.MetricPresetCategory, error) {
	return r.s.rows.Read(ctx, tx, r.id, errcode.Read)
}

// BulkGet reads each metric preset category of ids, for every signed-in user. One that does not
// exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.MetricPresetCategoryID) (query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory], error) {
	if err := metricpresetcategory.ValidateBulkIDs(errcode.Read, ids); err != nil {
		return query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory]{}, err
	}
	return pipeline.ReadSignedIn(ctx, s.std.Pipeline, bulkGetRead{s: s, ids: ids})
}

// bulkGetRead is the read of BulkGet.
type bulkGetRead struct {
	s   *Store
	ids []entity.MetricPresetCategoryID
}

func (bulkGetRead) Operation() rbac.Operation { return metricpresetcategory.BulkGetOperation() }

func (bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead) Read(ctx context.Context, tx pgx.Tx) (query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory], error) {
	var out query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory]
	raw := make([]uuid.UUID, len(r.ids))
	for i, id := range r.ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListMetricPresetCategoriesByIDs(ctx, tx, raw)
	if err != nil {
		return out, db.TranslateError(err, metricpresetcategory.Type(), errcode.Read)
	}
	found := make(map[entity.MetricPresetCategoryID]metricpresetcategory.MetricPresetCategory, len(rows))
	for _, row := range rows {
		found[row.ID] = toMetricPresetCategory(row)
	}
	for _, id := range r.ids {
		if v, ok := found[id]; ok {
			out.Successes = append(out.Successes, v)
		} else {
			err := errcode.NewEntity(metricpresetcategory.Type(), errcode.Read, errcode.NotFound)
			out.Failed = append(out.Failed, query.Failure[entity.MetricPresetCategoryID]{ID: id, Err: err})
		}
	}
	return out, nil
}

// Update changes the fields sent: a field left out stays and a null description is cleared.
func (s *Store) Update(ctx context.Context, id entity.MetricPresetCategoryID, in metricpresetcategory.UpdateInput) (metricpresetcategory.MetricPresetCategory, error) {
	return standard.Update(ctx, s.std, s.rows, metricpresetcategory.UpdateItem{ID: id, Input: in})
}

// Purge deletes the row in the request, and returns it as it was.
func (s *Store) Purge(ctx context.Context, id entity.MetricPresetCategoryID) (metricpresetcategory.MetricPresetCategory, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.MetricPresetCategoryID) (query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
