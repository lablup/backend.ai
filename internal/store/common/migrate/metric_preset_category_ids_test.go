package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

const (
	metricPresetsStep           = "metric_presets"
	metricPresetCategoryIDsStep = "metric_preset_category_ids"
)

// The ids of the seed files and of the three Deployment presets of 0047.
const (
	seedContainerCategory = "9a8382a2-73df-458f-ad40-a0797a9b0909"
	seedVllmCategory      = "8dd00ede-0381-45f5-87fd-5a28b1c3eb96"
	deploymentCPUPreset   = "b50aa296-5077-475d-bedc-9a2933bd8678"
	deploymentPresets     = `('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')`

	// The ids the database of main made.
	mainContainerCategory = "0192a1b2-0153-7000-8000-000000000001"
	mainVllmCategory      = "0192a1b2-0153-7000-8000-000000000002"
	adminCategory         = "0192a1b2-0153-7000-8000-000000000003"
)

const categoryRows = `SELECT string_agg(id || ' ' || name, ',' ORDER BY name) FROM public.metric_preset_categories`

func insertMainCategory(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO public.prometheus_query_preset_categories (id, name, description, created_at, updated_at)
		VALUES ($1, $2, 'made by main', '2026-01-02T03:04:05Z', '2026-02-03T04:05:06Z')`, id, name)
}

func insertMainPreset(t *testing.T, db *sql.DB, name, category string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO public.metric_presets (name, metric_name, query_template, category_id, options)
		VALUES ($1, 'm', 'm', $2, '{"filter_labels": [], "group_labels": []}')`, name, category)
}

// The categories main made take the ids of the seed files with their values and presets, and the
// Deployment presets 0047 left without a category get one. A category of another name stays.
func TestMigration0153MetricPresetCategoryIDsMovesTheCategoriesOfMain(t *testing.T) {
	t.Parallel()
	db := openBefore(t, metricPresetsStep)
	insertMainCategory(t, db, mainContainerCategory, "container")
	insertMainCategory(t, db, mainVllmCategory, "vllm-inference")
	insertMainCategory(t, db, adminCategory, "mine")
	insertMainPreset(t, db, "container preset", mainContainerCategory)
	insertMainPreset(t, db, "vllm preset", mainVllmCategory)
	insertMainPreset(t, db, "my preset", adminCategory)
	mustUpThrough(t, db, metricPresetCatalogStep)
	wantText(t, db, "3", `SELECT count(*) FROM public.metric_presets WHERE id IN `+deploymentPresets+` AND category_id IS NULL`)
	stamps := `SELECT string_agg(id || ' ' || updated_at, ',' ORDER BY id) FROM public.metric_presets`
	before := queryText(t, db, stamps)

	mustUpThrough(t, db, metricPresetCategoryIDsStep)

	wantText(t, db, seedContainerCategory+" container,"+adminCategory+" mine,"+seedVllmCategory+" vllm-inference", categoryRows)
	wantText(t, db, "made by main 2026-01-02 2026-02-03", `SELECT description || ' ' || (created_at AT TIME ZONE 'UTC')::date || ' ' || (updated_at AT TIME ZONE 'UTC')::date
		FROM public.metric_preset_categories WHERE id = '`+seedContainerCategory+`'`)
	for name, category := range map[string]string{"container preset": seedContainerCategory, "vllm preset": seedVllmCategory, "my preset": adminCategory} {
		wantText(t, db, category, `SELECT category_id FROM public.metric_presets WHERE name = '`+name+`'`)
	}
	wantText(t, db, "3", `SELECT count(*) FROM public.metric_presets WHERE id IN `+deploymentPresets+` AND category_id = '`+seedContainerCategory+`'`)
	wantText(t, db, before, stamps)
}

// A database with the ids of the seed files, and one with no category, keep their rows.
func TestMigration0153MetricPresetCategoryIDsKeepsTheSeedIDsAndNoCategory(t *testing.T) {
	t.Parallel()
	t.Run("seed ids", func(t *testing.T) {
		t.Parallel()
		db := openBefore(t, metricPresetsStep)
		insertMainCategory(t, db, seedContainerCategory, "container")
		insertMainCategory(t, db, seedVllmCategory, "vllm-inference")
		mustUpThrough(t, db, metricPresetCatalogStep)
		rows := `SELECT string_agg(c::text, ';' ORDER BY c.id) FROM public.metric_preset_categories c`
		presets := `SELECT string_agg(p::text, ';' ORDER BY p.id) FROM public.metric_presets p`
		beforeRows, beforePresets := queryText(t, db, rows), queryText(t, db, presets)

		mustUpThrough(t, db, metricPresetCategoryIDsStep)

		wantText(t, db, beforeRows, rows)
		wantText(t, db, beforePresets, presets)
	})
	t.Run("no category", func(t *testing.T) {
		t.Parallel()
		db := openThrough(t, metricPresetCategoryIDsStep)
		wantText(t, db, "0", `SELECT count(*) FROM public.metric_preset_categories`)
		wantText(t, db, "3", `SELECT count(*) FROM public.metric_presets WHERE id IN `+deploymentPresets+` AND category_id IS NULL`)
	})
}

// A renamed category keeps its id, a name under another id stays when the id of the seed file is
// taken, and a Deployment preset somebody changed keeps no category.
func TestMigration0153MetricPresetCategoryIDsLeavesWhatAnAdministratorChanged(t *testing.T) {
	db, notices := noticingBefore(t, metricPresetsStep)
	insertMainCategory(t, db, mainContainerCategory, "container")
	insertMainCategory(t, db, mainVllmCategory, "renamed vllm")
	insertMainCategory(t, db, seedVllmCategory, "renamed seed row")
	insertMainCategory(t, db, adminCategory, "vllm-inference")
	mustUpThrough(t, db, metricPresetCatalogStep)
	mustExec(t, db, `UPDATE public.metric_presets SET updated_at = created_at + interval '1 minute' WHERE id = '`+deploymentCPUPreset+`'`)

	mustUpThrough(t, db, metricPresetCategoryIDsStep)

	wantText(t, db, seedContainerCategory+" container,"+seedVllmCategory+" renamed seed row,"+mainVllmCategory+" renamed vllm,"+adminCategory+" vllm-inference", categoryRows)
	wantText(t, db, "", `SELECT category_id FROM public.metric_presets WHERE id = '`+deploymentCPUPreset+`'`)
	wantText(t, db, "2", `SELECT count(*) FROM public.metric_presets WHERE id IN `+deploymentPresets+` AND category_id = '`+seedContainerCategory+`'`)
	logged := strings.Join(notices(), "\n")
	for _, want := range []string{
		"1 metric preset categories took the id of the seed files",
		"1 metric preset categories keep their id",
		"1 Deployment metric presets keep no category",
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("no notice %q in %q", want, logged)
		}
	}
}
