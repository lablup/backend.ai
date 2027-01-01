package app_test

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// recipeCalls sends the lifecycle requests of recipes over both APIs.
type recipeCalls struct {
	t    *testing.T
	base string
}

func (c recipeCalls) text(v any) string {
	b, err := json.Marshal(v, json.Deterministic(true))
	require.NoError(c.t, err)
	return string(b)
}

func (c recipeCalls) rest(token, method, path string, body any) reply {
	raw := ""
	if body != nil {
		raw = c.text(body)
	}
	return as(c.t, token).do(method, c.base+app.APIPrefix+"/v2/recipes"+path, raw)
}

func (c recipeCalls) graphql(token, query string, variables map[string]any) reply {
	r := as(c.t, token).do(http.MethodPost, c.base+app.APIPrefix+"/admin/gql", c.text(map[string]any{"query": query, "variables": variables}))
	wantStatus(c.t, query, r, http.StatusOK)
	return r
}

// single sends the lifecycle mutation of name for one recipe.
func (c recipeCalls) single(token, name, id string) reply {
	return c.graphql(token, `mutation ($id: UUID!) { `+name+`(id: $id) { entityId state } }`, map[string]any{"id": id})
}

func (c recipeCalls) update(token, id string, input map[string]any) reply {
	return c.graphql(token, `mutation ($id: UUID!, $input: UpdateRecipeInput!) { updateRecipe(id: $id, input: $input) { name description } }`,
		map[string]any{"id": id, "input": input})
}

// refused checks that REST answers status and that GraphQL answers the same error code and
// message.
func (c recipeCalls) refused(step string, status int, rest, gql reply) {
	wantStatus(c.t, step, rest, status)
	require.Contains(c.t, c.text(gql.body), c.text(rest.body["error_code"]), step)
	if status < http.StatusInternalServerError && rest.body["msg"] != nil {
		require.Contains(c.t, c.text(gql.body), c.text(rest.body["msg"]), step)
	}
}

// workload is a row of a workload table that started from a recipe.
type workload struct{ table, settings string }

// workloads inserts a row in each workload table and makes it refer to the recipe. The rows
// have no owner: the foreign keys of the tables are off while they are inserted.
func workloads(t *testing.T, pool *pgxpool.Pool, project entity.ProjectID, recipeID string) []workload {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	require.NoError(t, err)
	defer conn.Release()
	exec := func(q string, args ...any) {
		_, err := conn.Exec(t.Context(), q, args...)
		require.NoError(t, err)
	}
	exec(`SET session_replication_role = replica`)
	exec(`INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ('s1', 'interactive', 1, 1, gen_random_uuid(), gen_random_uuid(), 'running', 'strict', '{}', 'running', now(), now())`)
	exec(`INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES (gen_random_uuid(), 1)`)
	exec(`INSERT INTO model_revisions (model_deployment_id, revision_number) VALUES (gen_random_uuid(), 1)`)
	exec(`SET session_replication_role = origin`)
	// A session is read with the domain of its project.
	exec(`UPDATE sessions SET project_id = $1`, project.UUID())
	var out []workload
	for _, table := range []string{"sessions", "deployment_revisions", "model_revisions"} {
		exec(`UPDATE `+table+` SET recipe_changed_fields = '{environ}', (recipe_revision_id, recipe_configuration_id) =
			(SELECT c.revision_id, c.id FROM recipe_configurations c JOIN recipes r ON r.current_revision_id = c.revision_id WHERE r.id = $1 LIMIT 1)`, recipeID)
		w := workload{table: table}
		require.NoError(t, conn.QueryRow(t.Context(), `SELECT (to_jsonb(w) - 'recipe_revision_id' - 'recipe_configuration_id')::text FROM `+table+` w
			WHERE recipe_revision_id IS NOT NULL AND recipe_configuration_id IS NOT NULL`).Scan(&w.settings))
		out = append(out, w)
	}
	return out
}

// A recipe is renamed, deleted, restored and purged over REST and GraphQL alike.
func TestServerRunsTheLifecycleOfARecipe(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	c := recipeCalls{t: t, base: startedServerAs(t, pool, bearerAuth{admin: admin, user: member})}

	var image, folder uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('cr', 'https://cr.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'secret', 'cr.example.com', 'lib', 'secret', 't', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}' FROM n RETURNING id`).Scan(&image))
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('secret', $1, '/mnt/secret', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, project.UUID()).Scan(&folder))
	hidden := func(step string, replies ...reply) {
		for _, r := range replies {
			require.NotContains(t, c.text(r.body), image.String(), step)
			require.NotContains(t, c.text(r.body), folder.String(), step)
		}
	}
	create := func(name string) string {
		r := c.rest("admin", http.MethodPost, "", map[string]any{
			"name": name, "kind": "session", "scope": map[string]any{"project_id": project.String()},
			"common_settings": map[string]any{"imageId": image.String()},
			"inputs": []any{map[string]any{"name": "data", "type": "vfolder", "default_vfolder_id": folder.String(),
				"target": map[string]any{"mount_destination": "/home/work/data"}}},
			"configurations": []any{map[string]any{"name": "cpu", "device_condition": map[string]any{"type": "cpu"}}},
		})
		wantStatus(t, "create "+name, r, http.StatusCreated)
		return r.body["id"].(string)
	}
	first, second := create("vllm"), create("other")

	// A member with the READ only.
	for _, move := range []struct{ path, mutation string }{{"delete", "deleteRecipe"}, {"restore", "restoreRecipe"}, {"purge", "purgeRecipe"}} {
		rest, gql := c.rest("user", http.MethodPost, "/"+first+"/"+move.path, nil), c.single("user", move.mutation, first)
		c.refused(move.path+" by a member", http.StatusForbidden, rest, gql)
		hidden(move.path, rest, gql)
	}
	c.refused("update by a member", http.StatusForbidden,
		c.rest("user", http.MethodPatch, "/"+first, map[string]any{"name": "x"}), c.update("user", first, map[string]any{"name": "x"}))
	for _, bulk := range []struct{ path, mutation, input string }{
		{"delete", "partialBulkDeleteRecipe", "PartialBulkDeleteRecipeInput"},
		{"restore", "partialBulkRestoreRecipe", "PartialBulkRestoreRecipeInput"},
		{"purge", "partialBulkPurgeRecipe", "PartialBulkPurgeRecipeInput"},
	} {
		input := map[string]any{"ids": []string{first}}
		rest := c.rest("user", http.MethodPost, "/partial-bulk-"+bulk.path, input)
		wantStatus(t, bulk.path, rest, http.StatusOK)
		require.Empty(t, rest.body["successes"], bulk.path)
		gql := c.graphql("user", `mutation ($input: `+bulk.input+`!) { `+bulk.mutation+`(input: $input) { successes { entityId } failed { id message } } }`,
			map[string]any{"input": input})
		require.Equal(t, c.text(rest.body["failed"]), c.text(gql.body["data"].(map[string]any)[bulk.mutation].(map[string]any)["failed"]), bulk.path)
		hidden(bulk.path, rest, gql)
	}

	// The name and the description.
	updated := c.rest("admin", http.MethodPatch, "/"+first, map[string]any{"name": "renamed", "description": "d"})
	wantStatus(t, "update", updated, http.StatusOK)
	require.Equal(t, "d", updated.body["description"])
	require.Equal(t, `{"data":{"updateRecipe":{"description":null,"name":"vllm"}}}`,
		c.text(c.update("admin", first, map[string]any{"name": "vllm", "description": nil}).body))
	c.refused("a taken name", http.StatusConflict,
		c.rest("admin", http.MethodPatch, "/"+first, map[string]any{"name": "other"}), c.update("admin", first, map[string]any{"name": "other"}))
	wantStatus(t, "an empty name", c.rest("admin", http.MethodPatch, "/"+first, map[string]any{"name": ""}), http.StatusBadRequest)
	require.Contains(t, c.text(c.update("admin", first, map[string]any{"name": ""}).body), `"request_validate_bad-request"`)

	c.refused("purge of a recipe not deleted", http.StatusConflict,
		c.rest("admin", http.MethodPost, "/"+first+"/purge", nil), c.single("admin", "purgeRecipe", first))

	// Delete, take the name and restore.
	deleted := c.rest("admin", http.MethodPost, "/"+first+"/delete", nil)
	wantStatus(t, "delete", deleted, http.StatusOK)
	require.Equal(t, "deleted", deleted.body["state"])
	require.Contains(t, c.text(c.single("admin", "deleteRecipe", first).body), `"state":"DELETED"`)
	for _, input := range []map[string]any{{"name": "x"}, {}} {
		c.refused("update of a deleted recipe", http.StatusConflict,
			c.rest("admin", http.MethodPatch, "/"+first, input), c.update("admin", first, input))
	}
	taker := create("vllm")
	c.refused("restore of a taken name", http.StatusConflict,
		c.rest("admin", http.MethodPost, "/"+first+"/restore", nil), c.single("admin", "restoreRecipe", first))
	renamed := c.rest("admin", http.MethodPost, "/partial-bulk-update", map[string]any{"items": []any{
		map[string]any{"id": taker, "input": map[string]any{"name": "taker"}},
		map[string]any{"id": uuid.Must(uuid.NewV7()).String(), "input": map[string]any{"name": "missing"}},
	}})
	wantStatus(t, "partial bulk update", renamed, http.StatusOK)
	require.Len(t, renamed.body["successes"], 1)
	require.Len(t, renamed.body["failed"], 1)
	require.Contains(t, c.text(c.single("admin", "restoreRecipe", first).body), `"state":"READY"`)

	// Purge empties the references of the workloads and keeps their settings.
	started := workloads(t, pool, project, first)
	var sessionID string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id::text FROM sessions`).Scan(&sessionID))
	session := func() map[string]any {
		r := as(t, "admin").do(http.MethodGet, c.base+app.APIPrefix+"/v2/sessions/"+sessionID, "")
		wantStatus(t, "session", r, http.StatusOK)
		return r.body
	}
	require.Equal(t, first, session()["recipe_id"])
	wantStatus(t, "delete", c.rest("admin", http.MethodPost, "/"+first+"/delete", nil), http.StatusOK)
	purged := c.rest("admin", http.MethodPost, "/"+first+"/purge", nil)
	wantStatus(t, "purge", purged, http.StatusOK)
	require.Equal(t, first, purged.body["id"])
	for _, w := range started {
		var references, settings string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT concat(recipe_revision_id, recipe_configuration_id),
			(to_jsonb(w) - 'recipe_revision_id' - 'recipe_configuration_id')::text FROM `+w.table+` w`).Scan(&references, &settings))
		require.Empty(t, references, w.table)
		require.Equal(t, w.settings, settings, w.table)
	}
	after := session()
	for _, field := range []string{"recipe_id", "recipe_revision_id", "recipe_configuration_id"} {
		require.Nil(t, after[field], field)
	}
	require.Equal(t, []any{"environ"}, after["recipe_changed_fields"])
	c.refused("read of a purged recipe", http.StatusNotFound, c.rest("admin", http.MethodGet, "/"+first, nil),
		c.graphql("admin", `{ recipe(id: "`+first+`") { entityId } }`, nil))

	wantStatus(t, "bulk delete", c.rest("admin", http.MethodPost, "/partial-bulk-delete", map[string]any{"ids": []string{second, taker}}), http.StatusOK)
	restored := c.rest("admin", http.MethodPost, "/partial-bulk-restore", map[string]any{"ids": []string{taker}})
	require.Len(t, restored.body["successes"], 1)
	require.Contains(t, c.text(c.single("admin", "purgeRecipe", second).body), second)
	wantStatus(t, "delete", c.rest("admin", http.MethodPost, "/"+taker+"/delete", nil), http.StatusOK)
	wantStatus(t, "restore", c.rest("admin", http.MethodPost, "/"+taker+"/restore", nil), http.StatusOK)
	wantStatus(t, "delete", c.rest("admin", http.MethodPost, "/"+taker+"/delete", nil), http.StatusOK)
	last := c.rest("admin", http.MethodPost, "/partial-bulk-purge", map[string]any{"ids": []string{taker}})
	require.Len(t, last.body["successes"], 1)

	require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, action := range []string{
			"update_recipe", "soft_delete_recipe", "restore_recipe", "purge_recipe", "partial_bulk_update_recipes",
			"partial_bulk_soft_delete_recipes", "partial_bulk_restore_recipes", "partial_bulk_purge_recipes",
		} {
			var n int
			if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = $1`, action).Scan(&n); err != nil {
				return err
			}
			require.Positive(t, n, action)
		}
		return nil
	}))
}
