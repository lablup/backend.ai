package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

const workloadRecipeStep = "workload_recipe"

// workloadTables are the tables that keep the recipe a workload started from.
func workloadTables() []string {
	return []string{"sessions", "deployment_revisions", "model_revisions"}
}

// workloadRecipeDB is recipeDB with one row in each workload table, inserted before the
// migration that adds the recipe columns. The rows have no owner: the foreign keys of the
// workload tables are off while they are inserted.
func workloadRecipeDB(t *testing.T) *sql.DB {
	t.Helper()
	db := openBefore(t, workloadRecipeStep)
	// One connection, as session_replication_role is a setting of a connection. mustUpThrough
	// does not wait for a second one: goose runs the lock and every migration on the one it takes.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `INSERT INTO public.recipes (id, name, kind, scope_type) VALUES ($1, 'r1', 'session', 'public'), ($2, 'r2', 'session', 'public')`, rcRecipe, rcOther)
	mustExec(t, db, `INSERT INTO public.recipe_revisions (id, recipe_id, number) VALUES ($1, $2, 1), ($3, $4, 1)`, rcRevision, rcRecipe, rcForeign, rcOther)
	mustExec(t, db, `INSERT INTO public.recipe_configurations (id, revision_id, name, rank, device_condition) VALUES ($1, $2, 'c1', 1, 'named')`, rcConfig, rcRevision)
	withoutForeignKeys(t, db,
		`INSERT INTO public.sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ('s1', 'interactive', 1, 1, gen_random_uuid(), gen_random_uuid(), 'running', 'strict', '{}', 'running', now(), now())`,
		`INSERT INTO public.deployment_revisions (deployment_id, revision_number) VALUES (gen_random_uuid(), 1)`,
		`INSERT INTO public.model_revisions (model_deployment_id, revision_number) VALUES (gen_random_uuid(), 1)`)
	return db
}

// settingsOf is every column of the row of a workload table but the two references.
func settingsOf(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	return queryText(t, db, `SELECT (to_jsonb(w) - 'recipe_revision_id' - 'recipe_configuration_id')::text FROM public.`+table+` AS w`)
}

// referencesOf is "revision,configuration" of the row of a workload table, empty when both are
// NULL.
func referencesOf(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	return queryText(t, db, `SELECT concat_ws(',', recipe_revision_id, recipe_configuration_id) FROM public.`+table)
}

func TestAPurgedRecipeLeavesTheSettingsOfAWorkload(t *testing.T) {
	t.Parallel()
	db := workloadRecipeDB(t)
	mustUpThrough(t, db, workloadRecipeStep)

	for _, table := range workloadTables() {
		// A row that was there before the migration refers to no recipe.
		wantText(t, db, "|{}", `SELECT concat(recipe_revision_id, recipe_configuration_id, '|', recipe_changed_fields) FROM public.`+table)
		update := `UPDATE public.` + table + ` SET recipe_revision_id = $1, recipe_configuration_id = $2, recipe_changed_fields = '{environ,shmem}'`
		constraint := "fk_" + table + "_recipe_configuration_id_revision_id"
		// The configuration of another revision, and one of the two alone.
		for _, pair := range [][2]any{{rcForeign, rcConfig}, {rcRevision, nil}, {nil, rcConfig}} {
			wantRefused(t, execError(t, db, update, pair[0], pair[1]), constraint)
		}
		mustExec(t, db, update, rcRevision, rcConfig)
	}
	before := map[string]string{}
	for _, table := range workloadTables() {
		before[table] = settingsOf(t, db, table)
	}

	if err := deleteRow(t, db, "recipes", rcRecipe); err != nil {
		t.Fatal(err)
	}

	for _, table := range workloadTables() {
		if got := referencesOf(t, db, table); got != "" {
			t.Errorf("%s still refers to %q", table, got)
		}
		if got := settingsOf(t, db, table); got != before[table] {
			t.Errorf("%s changed\n got %s\nwant %s", table, got, before[table])
		}
	}
}

// The statement the foreign key runs for a deleted configuration reads the index, not the
// table.
func TestADeletedRecipeRowIsFoundByAnIndex(t *testing.T) {
	t.Parallel()
	db := openThrough(t, workloadRecipeStep)
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET enable_seqscan = off`)
	mustExec(t, db, `SET plan_cache_mode = force_generic_plan`)
	for _, table := range workloadTables() {
		mustExec(t, db, `PREPARE `+table+` (uuid, uuid) AS UPDATE ONLY public.`+table+`
			SET recipe_configuration_id = NULL, recipe_revision_id = NULL
			WHERE $1 = recipe_configuration_id AND $2 = recipe_revision_id`)
		plan := planOf(t, db, `EXPLAIN EXECUTE `+table+` ('`+rcConfig+`', '`+rcRevision+`')`)
		t.Log(plan)
		if !strings.Contains(plan, "ix_"+table+"_recipe_revision_id") || !strings.Contains(plan, "Index Cond") {
			t.Errorf("%s does not read the index\n%s", table, plan)
		}
	}
}

func planOf(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}
