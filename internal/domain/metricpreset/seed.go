package metricpreset

import "github.com/lablup/backend.ai/internal/domain/entity"

// SeedInput is one metric preset of a seed file: the id the row has and the fields of a create.
type SeedInput struct {
	ID entity.MetricPresetID
	CreateInput
}

// SeedResult is the answer of a seed of one metric preset: the row, and whether the seed made
// it. A preset that exists is not changed.
type SeedResult struct {
	Preset  MetricPreset
	Created bool
}
