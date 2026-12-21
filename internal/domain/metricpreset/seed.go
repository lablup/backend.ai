package metricpreset

import (
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// SeedInput is one metric preset of a seed file: the id the row has and the fields of a create.
type SeedInput struct {
	ID entity.MetricPresetID
	CreateInput
}

// SeedResult is the answer of a seed of one metric preset: the row and what the seed did.
// Created: the row was made. Updated: the category of a row migration 0047 made was filled.
// ExistingID: no row had the id, but this row has the name, metric name and category, so none was
// made. A preset that exists is not changed otherwise.
type SeedResult struct {
	Preset     MetricPreset
	Created    bool
	Updated    bool
	ExistingID *entity.MetricPresetID
}

// migratedDeploymentPresets are the ids of the three Deployment presets migration 0047 makes with
// no category on a new database.
func migratedDeploymentPresets() []uuid.UUID {
	return []uuid.UUID{
		uuid.MustParse("b50aa296-5077-475d-bedc-9a2933bd8678"),
		uuid.MustParse("4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be"),
		uuid.MustParse("a970bd04-2d53-4ba0-8e9f-87ab163a4c94"),
	}
}

// FillsCategoryOf reports whether the seed fills the category of cur: cur is one of the three
// presets migration 0047 makes, it has no category and the seed has one. The store also requires
// that nobody changed the row since it was made.
func (in SeedInput) FillsCategoryOf(cur MetricPreset) bool {
	return in.CategoryID != nil && cur.CategoryID == nil && slices.Contains(migratedDeploymentPresets(), cur.ID.UUID())
}
