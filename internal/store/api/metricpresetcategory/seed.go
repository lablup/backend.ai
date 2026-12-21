package metricpresetcategorystore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Seed makes the category of a seed file with the id of the file and its node in the public
// scope, and leaves one with that id as it is. A category of the same name under another id is
// a conflict that names both ids. It runs as the worker (pipeline.WriteAsWorker):
// no acting user, gate decision or audit entry. A second run changes nothing.
func (s *Store) Seed(ctx context.Context, in metricpresetcategory.SeedInput) (metricpresetcategory.SeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, seedWrite{s: s, in: in})
}

type seedWrite struct {
	s  *Store
	in metricpresetcategory.SeedInput
}

func (w seedWrite) Write(ctx context.Context, tx pgx.Tx) (metricpresetcategory.SeedResult, error) {
	if err := w.in.Validate(); err != nil {
		return metricpresetcategory.SeedResult{}, err
	}
	cur, found, err := db.Optional(w.s.q.GetMetricPresetCategory(ctx, tx, w.in.ID))
	if err != nil {
		return metricpresetcategory.SeedResult{}, db.TranslateError(err, metricpresetcategory.Type(), errcode.Create)
	}
	if found {
		return metricpresetcategory.SeedResult{Category: toMetricPresetCategory(cur)}, nil
	}
	ids, err := w.s.q.LookupMetricPresetCategoryIDByName(ctx, tx, w.in.Name)
	if err != nil {
		return metricpresetcategory.SeedResult{}, db.TranslateError(err, metricpresetcategory.Type(), errcode.Create)
	}
	if len(ids) > 0 {
		return metricpresetcategory.SeedResult{}, errcode.NewEntity(metricpresetcategory.Type(), errcode.Create, errcode.Conflict).
			WithMsg(fmt.Sprintf("the category %q has the id %s, the seed file has the id %s", w.in.Name, ids[0].UUID(), w.in.ID.UUID()))
	}
	id := w.in.ID
	v, err := row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in.CreateInput, id: &id, public: w.s.public})
	if err != nil {
		return metricpresetcategory.SeedResult{}, err
	}
	return metricpresetcategory.SeedResult{Category: v, Created: true}, nil
}
