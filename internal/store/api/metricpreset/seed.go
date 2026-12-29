package metricpresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Seed makes the metric preset of a seed file with the id of the file. A row with that id is left as it is, except that the category of a preset migration 0047
// made is filled when the row has none and was not changed since (metricpreset.SeedInput.FillsCategoryOf).
// With no row of that id, a row of the same name, metric name and category (one a main database
// carries under another id) is left as it is and returned in ExistingID. It runs as the worker
// (pipeline.WriteAsWorker): no acting user, gate decision or audit entry. A second run changes nothing.
func (s *Store) Seed(ctx context.Context, in metricpreset.SeedInput) (metricpreset.SeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, seedWrite{s: s, in: in})
}

// MissingCategories returns the ids of ids that no metric preset category has.
func (s *Store) MissingCategories(ctx context.Context, ids []entity.MetricPresetCategoryID) ([]entity.MetricPresetCategoryID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	found, err := pipeline.ReadPublic(ctx, s.std.Pipeline, existingCategoriesRead{q: s.q, ids: raw})
	if err != nil {
		return nil, db.TranslateError(err, metricpreset.Type(), errcode.Read)
	}
	have := make(map[entity.MetricPresetCategoryID]bool, len(found))
	for _, id := range found {
		have[id] = true
	}
	var out []entity.MetricPresetCategoryID
	for _, id := range ids {
		if !have[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// existingCategoriesRead reads which category ids exist, for the check before a seed.
type existingCategoriesRead struct {
	q   *sqlgen.Queries
	ids []uuid.UUID
}

func (existingCategoriesRead) Operation() rbac.Operation {
	return metricpreset.GetOperation().Operation
}

func (existingCategoriesRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r existingCategoriesRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]entity.MetricPresetCategoryID, error) {
	return r.q.ListExistingMetricPresetCategoryIDs(ctx, tx, r.ids)
}

type seedWrite struct {
	s  *Store
	in metricpreset.SeedInput
}

func (w seedWrite) Write(ctx context.Context, tx pgx.Tx) (metricpreset.SeedResult, error) {
	if err := w.in.Validate(); err != nil {
		return metricpreset.SeedResult{}, err
	}
	if err := w.s.checkQuery(errcode.Create, w.in.QueryTemplate); err != nil {
		return metricpreset.SeedResult{}, err
	}
	q := w.s.q
	cur, found, err := db.Optional(q.GetMetricPreset(ctx, tx, w.in.ID))
	if err != nil {
		return metricpreset.SeedResult{}, db.TranslateError(err, metricpreset.Type(), errcode.Create)
	}
	if found {
		got := toMetricPreset(cur)
		if !w.in.FillsCategoryOf(got) {
			return metricpreset.SeedResult{Preset: got}, nil
		}
		filled, ok, err := db.Optional(q.FillMetricPresetSeedCategory(ctx, tx, sqlgen.FillMetricPresetSeedCategoryParams{
			ID: w.in.ID, CategoryID: w.in.CategoryID,
		}))
		if err != nil {
			return metricpreset.SeedResult{}, db.TranslateError(err, metricpreset.Type(), errcode.Update)
		}
		if !ok {
			return metricpreset.SeedResult{Preset: got}, nil
		}
		return metricpreset.SeedResult{Preset: toMetricPreset(sqlgen.GetMetricPresetRow(filled)), Updated: true}, nil
	}
	var category uuid.NullUUID
	if w.in.CategoryID != nil {
		category = uuid.NullUUID{UUID: w.in.CategoryID.UUID(), Valid: true}
	}
	ids, err := q.LookupMetricPresetIDByIdentity(ctx, tx, sqlgen.LookupMetricPresetIDByIdentityParams{
		Name: w.in.Name, MetricName: w.in.MetricName, CategoryID: category,
	})
	if err != nil {
		return metricpreset.SeedResult{}, db.TranslateError(err, metricpreset.Type(), errcode.Create)
	}
	if len(ids) > 0 {
		other, err := q.GetMetricPreset(ctx, tx, ids[0])
		if err != nil {
			return metricpreset.SeedResult{}, db.TranslateError(err, metricpreset.Type(), errcode.Create)
		}
		return metricpreset.SeedResult{Preset: toMetricPreset(other), ExistingID: &ids[0]}, nil
	}
	id := w.in.ID
	v, err := createSpec{q: q, in: w.in.CreateInput, id: &id}.Insert(ctx, tx)
	if err != nil {
		return metricpreset.SeedResult{}, err
	}
	return metricpreset.SeedResult{Preset: v, Created: true}, nil
}
