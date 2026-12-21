package metricpresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Seed makes the metric preset of a seed file with the id of the file and its node in the public
// scope, and leaves one with that id as it is. It runs as the worker (pipeline.WriteAsWorker):
// no acting user, gate decision or audit entry. A second run changes nothing.
func (s *Store) Seed(ctx context.Context, in metricpreset.SeedInput) (metricpreset.SeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, seedWrite{s: s, in: in})
}

type seedWrite struct {
	s  *Store
	in metricpreset.SeedInput
}

func (w seedWrite) Write(ctx context.Context, tx pgx.Tx) (metricpreset.SeedResult, error) {
	if err := w.in.Validate(); err != nil {
		return metricpreset.SeedResult{}, err
	}
	cur, found, err := db.Optional(w.s.q.GetMetricPreset(ctx, tx, w.in.ID))
	if err != nil {
		return metricpreset.SeedResult{}, db.TranslateError(err, metricpreset.Type(), errcode.Create)
	}
	if found {
		return metricpreset.SeedResult{Preset: toMetricPreset(cur)}, nil
	}
	id := w.in.ID
	v, err := row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in.CreateInput, id: &id, public: w.s.public})
	if err != nil {
		return metricpreset.SeedResult{}, err
	}
	return metricpreset.SeedResult{Preset: v, Created: true}, nil
}
