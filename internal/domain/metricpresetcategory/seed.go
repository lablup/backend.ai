package metricpresetcategory

import "github.com/lablup/backend.ai/internal/domain/entity"

// SeedInput is one category of a seed file: the id the row has and the fields of a create.
type SeedInput struct {
	ID entity.MetricPresetCategoryID
	CreateInput
}

// SeedResult is the answer of a seed of one category: the row, and whether the seed made it.
// A category that exists is not changed.
type SeedResult struct {
	Category MetricPresetCategory
	Created  bool
}
