package metricpresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Preset reads a metric preset to start a run. It makes no decision: every preset is readable in
// the public scope, and the run is decided by Authorize on the target type this read returns. A
// preset that does not exist is NotFound. The auto scaling of a deployment, which has no acting
// user, reads its rule's preset with it too.
func (s *Store) Preset(ctx context.Context, id entity.MetricPresetID) (metricpreset.MetricPreset, error) {
	return pipeline.ReadPublic(ctx, s.std.Pipeline, presetRead{s: s, id: id})
}

// presetRead is the read of Preset.
type presetRead struct {
	s  *Store
	id entity.MetricPresetID
}

func (presetRead) Operation() rbac.Operation { return metricpreset.GetOperation().Operation }

// ReadTarget is the primary: the target type read here chooses the requirement Authorize
// decides, and Authorize reads it from the primary again.
func (presetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r presetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (metricpreset.MetricPreset, error) {
	return r.s.readPreset(ctx, tx, r.id)
}

func (s *Store) readPreset(ctx context.Context, tx pgx.Tx, id entity.MetricPresetID) (metricpreset.MetricPreset, error) {
	got, err := s.q.GetMetricPreset(ctx, tx, id)
	if err != nil {
		return metricpreset.MetricPreset{}, db.TranslateError(err, metricpreset.Type(), errcode.Read)
	}
	return toMetricPreset(got), nil
}

// Authorize decides the requirement of a run of the preset p for the acting user: the access
// metricpreset.MetricPreset.ScopedAccess or GlobalAccess made of the target type of p. The
// target type is read again in the transaction of the decision, and a preset that changed it
// meanwhile is a Conflict. It reads and records no audit entry. A refusal is Forbidden.
func (s *Store) Authorize(ctx context.Context, p metricpreset.MetricPreset, a metricpreset.Access) error {
	_, err := pipeline.Read(ctx, s.std.Pipeline, authorizeRead{s: s, preset: p, access: a})
	return err
}

// authorizeRead is the read of Authorize.
type authorizeRead struct {
	s      *Store
	preset metricpreset.MetricPreset
	access metricpreset.Access
}

func (r authorizeRead) Requirement() rbac.Requirement { return r.access.Requirement }

func (authorizeRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r authorizeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (struct{}, error) {
	now, err := r.s.readPreset(ctx, tx, r.preset.ID)
	if err != nil {
		return struct{}{}, err
	}
	if !sameTarget(now.TargetType, r.preset.TargetType) {
		return struct{}{}, errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Conflict).
			WithMsg("the target type of the preset changed: run it again")
	}
	return struct{}{}, nil
}

func sameTarget(a, b *metricpreset.TargetType) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// AuthorizePreview decides the run of a template that is not stored: the global CREATE of the
// metric presets. A refusal is Forbidden.
func (s *Store) AuthorizePreview(ctx context.Context) error {
	_, err := pipeline.Read(ctx, s.std.Pipeline, previewRead{})
	return err
}

// previewRead is the read of AuthorizePreview: its work is the call to the metric store, which
// runs after the read.
type previewRead struct{}

func (previewRead) Requirement() rbac.Requirement {
	return metricpreset.PreviewAccess().Requirement
}

func (previewRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (previewRead) Read(context.Context, pgx.Tx, pipeline.Granted) (struct{}, error) {
	return struct{}{}, nil
}
