package runtimevariantstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// recipeState is the references of a revision and what a purge must not change in its recipe.
func (e *env) recipeState(t *testing.T, revision uuid.UUID) (references, recipe string) {
	t.Helper()
	if err := e.pool.QueryRow(t.Context(), `SELECT
		(SELECT string_agg(f.location || ':' || f.kind || '=' || CASE WHEN num_nonnulls(f.runtime_variant_id, f.runtime_variant_preset_id) = 0
			THEN 'deleted' ELSE 'kept' END, ',' ORDER BY f.location) FROM recipe_references f WHERE f.revision_id = v.id),
		concat_ws('|', r.updated_at, s.status, s.verified_at)
		FROM recipe_revisions v JOIN recipes r ON r.id = v.recipe_id JOIN recipe_device_supports s ON s.revision_id = v.id
		WHERE v.id = $1`, revision).Scan(&references, &recipe); err != nil {
		t.Fatal(err)
	}
	return references, recipe
}

// Each path that purges a runtime variant or a preset succeeds on what a recipe names.
func TestPurgeOfWhatARecipeNamesLeavesADeletedReference(t *testing.T) {
	e := newEnv(t)
	single, bulk, kept := e.variant(t, "single"), e.variant(t, "bulk"), e.variant(t, "kept")
	ofSingle, ofBulk := e.preset(t, single.ID, "of-single", nil), e.preset(t, bulk.ID, "of-bulk", nil)
	one, many := e.preset(t, kept.ID, "one", nil), e.preset(t, kept.ID, "many", nil)

	var revision uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `WITH r AS (INSERT INTO recipes (name, kind, scope_type, updated_at)
			VALUES ('r', 'model_deployment', 'public', '2020-01-01') RETURNING id),
		v AS (INSERT INTO recipe_revisions (recipe_id, number) SELECT id, 1 FROM r RETURNING id),
		c AS (INSERT INTO recipe_configurations (revision_id, name, rank, device_condition)
			SELECT id, 'c', 1, 'cpu' FROM v RETURNING id, revision_id),
		s AS (INSERT INTO recipe_device_supports (revision_id, configuration_id, status, verified_at)
			SELECT revision_id, id, 'verified', '2020-01-01' FROM c)
		SELECT revision_id FROM c`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	variants := map[string]entity.RuntimeVariantID{"variant.bulk": bulk.ID, "variant.kept": kept.ID, "variant.single": single.ID}
	for location, id := range variants {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO recipe_references (revision_id, location, kind, runtime_variant_id)
			VALUES ($1, $2, 'runtime_variant', $3)`, revision, location, id.UUID()); err != nil {
			t.Fatal(err)
		}
	}
	presets := map[string]entity.RuntimeVariantPresetID{
		"preset.bulk": ofBulk.ID, "preset.many": many.ID, "preset.one": one.ID, "preset.single": ofSingle.ID,
	}
	for location, id := range presets {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO recipe_references (revision_id, location, kind, runtime_variant_preset_id)
			VALUES ($1, $2, 'runtime_variant_preset', $3)`, revision, location, id.UUID()); err != nil {
			t.Fatal(err)
		}
	}
	_, before := e.recipeState(t, revision)

	if _, err := e.variants.Purge(e.admin, single.ID); err != nil {
		t.Fatal(err)
	}
	if res, err := e.variants.PartialBulkPurge(e.admin, []entity.RuntimeVariantID{bulk.ID}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("PartialBulkPurge of the runtime variant = %+v, %v", res, err)
	}
	if _, err := e.presets.Purge(e.admin, one.ID); err != nil {
		t.Fatal(err)
	}
	if res, err := e.presets.PartialBulkPurge(e.admin, []entity.RuntimeVariantPresetID{many.ID}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("PartialBulkPurge of the preset = %+v, %v", res, err)
	}

	references, after := e.recipeState(t, revision)
	want := "preset.bulk:runtime_variant_preset=deleted,preset.many:runtime_variant_preset=deleted," +
		"preset.one:runtime_variant_preset=deleted,preset.single:runtime_variant_preset=deleted," +
		"variant.bulk:runtime_variant=deleted,variant.kept:runtime_variant=kept,variant.single:runtime_variant=deleted"
	if references != want {
		t.Errorf("references = %s, want %s", references, want)
	}
	if after != before {
		t.Errorf("recipe = %s, want %s", after, before)
	}
}
