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
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// recipeStartEnv is a server with a project whose user may create sessions from its recipes,
// a resource group with two H100 and helpers that post to it.
type recipeStartEnv struct {
	pool *pgxpool.Pool
	// base is the address of the server.
	base                  string
	w                     *sessionstoretest.World
	model, folder, hidden uuid.UUID
	text                  func(any) string
	post                  func(token, path string, body map[string]any) reply
	made                  func(name, kind string, common map[string]any, inputs []any, configurations ...any) string
	configuration         func(name string, condition, settings map[string]any) map[string]any
	slot                  func(name, quantity string) map[string]any
	configurationID       func(recipeID, name string) string
}

func newRecipeStartEnv(t *testing.T) recipeStartEnv {
	t.Helper()
	pool := migrationtest.New(t)
	w := sessionstoretest.New(t, pool)
	user := entity.NewID[entity.UserKind](w.User)
	admin := entity.NewID[entity.UserKind](w.NewUser(t))
	project := entity.NewID[entity.ProjectKind](w.Project)
	provision := func(id entity.RuntimeID) {
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{project.Runtime()})
		}))
	}
	provision(entity.NewID[entity.ImageKind](w.Image).Runtime())
	provision(entity.NewID[entity.ResourceGroupKind](w.Group).Runtime())
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: session.Type(), Perm: rbac.PermissionCreate}, {On: session.Type(), Perm: rbac.PermissionRead},
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.ResourceGroupKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	var model, folder uuid.UUID
	w.Scan(t, &model, `INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', 'H100', 85899345920) RETURNING id`)
	w.GPUAgent(t, w.Group, 2, "85899345920")
	w.Exec(t, `UPDATE agent_devices SET device_model_id = @id`, pgx.NamedArgs{"id": model})
	w.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) SELECT id, @mem, 549755813888 FROM agents`,
		pgx.NamedArgs{"mem": w.Mem})
	w.Scan(t, &folder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('secret-folder', @p, '/mnt/secret', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, pgx.NamedArgs{"p": w.Project})
	var domain uuid.UUID
	w.Scan(t, &domain, `SELECT domain_id FROM projects WHERE id = @id`, pgx.NamedArgs{"id": w.Project})
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, pool, domain, project.UUID())
	// A group the project can use and the caller cannot read.
	hidden := w.NewGroup(t, true)

	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: user})
	text := func(v any) string {
		b, err := json.Marshal(v, json.Deterministic(true))
		require.NoError(t, err)
		return string(b)
	}
	post := func(token, path string, body map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+app.APIPrefix+path, text(body))
	}
	configuration := func(name string, condition, settings map[string]any) map[string]any {
		return map[string]any{"name": name, "settings": settings, "device_condition": condition}
	}
	slot := func(name, quantity string) map[string]any {
		return map[string]any{"slotName": name, "quantity": quantity}
	}
	made := func(name, kind string, common map[string]any, inputs []any, configurations ...any) string {
		r := post("admin", "/v2/recipes", map[string]any{
			"name": name, "kind": kind, "scope": map[string]any{"project_id": w.Project},
			"common_settings": common, "inputs": inputs, "configurations": configurations,
		})
		wantStatus(t, name, r, http.StatusCreated)
		return r.body["id"].(string)
	}
	configurationID := func(recipeID, name string) string {
		var id uuid.UUID
		w.Scan(t, &id, `SELECT c.id FROM recipe_configurations c JOIN recipes r ON r.current_revision_id = c.revision_id
			WHERE r.id = @id AND c.name = @name`, pgx.NamedArgs{"id": recipeID, "name": name})
		return id.String()
	}
	return recipeStartEnv{
		pool: pool, base: base, w: w, model: model, folder: folder, hidden: hidden, text: text, post: post, made: made,
		configuration: configuration, slot: slot, configurationID: configurationID,
	}
}

// A session starts from a recipe over both APIs with the first suggestion, what the request
// writes wins over the recipe, and what the caller cannot use is refused without its id.
func TestServerStartsASessionFromARecipe(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	pool, w, post, made, configuration, slot, configurationID := e.pool, e.w, e.post, e.made, e.configuration, e.slot, e.configurationID
	model, folder, hidden, text := e.model, e.folder, e.hidden, e.text
	common := map[string]any{"imageId": w.Image, "resources": []any{slot("cpu", "1")}}
	cpu := map[string]any{"type": "cpu"}
	inputs := []any{map[string]any{"name": "mode", "type": "text", "default": "fast", "target": map[string]any{"environ": "MODE"}}}
	plain := made("plain", "session", common, inputs,
		configuration("first", cpu, map[string]any{"tag": "a"}), configuration("second", cpu, map[string]any{"tag": "b"}))
	var revision uuid.UUID
	w.Scan(t, &revision, `SELECT current_revision_id FROM recipes WHERE id = @id`, pgx.NamedArgs{"id": plain})

	// The stored values of a session.
	type stored struct {
		revision, configuration, tag, environ string
		changed                               []string
	}
	of := func(sessionID any) stored {
		var out stored
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT coalesce(s.recipe_revision_id::text, ''), coalesce(s.recipe_configuration_id::text, ''),
			coalesce(s.tag, ''), coalesce((SELECT string_agg(e.key || '=' || e.value, ',' ORDER BY e.key) FROM kernel_group_environ e
				JOIN kernel_groups g ON g.id = e.kernel_group_id WHERE g.session_id = s.id), ''), s.recipe_changed_fields
			FROM sessions s WHERE s.id = $1`, sessionID).Scan(&out.revision, &out.configuration, &out.tag, &out.environ, &out.changed))
		return out
	}

	// A project, a recipe and a name make the session of the first suggestion, over REST.
	got := post("user", "/v2/sessions", map[string]any{"project_id": w.Project, "name": "rest", "recipe": map[string]any{"recipe_id": plain}})
	wantStatus(t, "rest", got, http.StatusCreated)
	require.Equal(t, plain, got.body["recipe_id"])
	require.Equal(t, revision.String(), got.body["recipe_revision_id"])
	require.Equal(t, configurationID(plain, "first"), got.body["recipe_configuration_id"])
	require.Equal(t, stored{
		revision: revision.String(), configuration: configurationID(plain, "first"), tag: "a", environ: "MODE=fast", changed: []string{},
	}, of(got.body["id"]))

	// The same over GraphQL, with a configuration, values of the user and of the request.
	answer := post("user", "/admin/gql", map[string]any{
		"query": `mutation ($input: CreateSessionInput!) { createSession(input: $input) {
			entityId recipe { entityId } recipeRevision { fieldId } recipeConfiguration { fieldId } recipeChangedFields } }`,
		"variables": map[string]any{"input": map[string]any{
			"projectId": w.Project, "name": "graphql", "tag": "mine",
			"recipe": map[string]any{"recipeId": plain, "configurationId": configurationID(plain, "second"), "inputs": map[string]any{"mode": "slow"}},
		}},
	})
	wantStatus(t, "graphql", answer, http.StatusOK)
	require.Nil(t, answer.body["errors"], text(answer.body))
	node := answer.body["data"].(map[string]any)["createSession"].(map[string]any)
	require.Equal(t, plain, node["recipe"].(map[string]any)["entityId"])
	require.Equal(t, revision.String(), node["recipeRevision"].(map[string]any)["fieldId"])
	require.Equal(t, configurationID(plain, "second"), node["recipeConfiguration"].(map[string]any)["fieldId"])
	require.Equal(t, []any{"tag", "inputs.mode"}, node["recipeChangedFields"])
	require.Equal(t, stored{
		revision: revision.String(), configuration: configurationID(plain, "second"), tag: "mine", environ: "MODE=slow",
		changed: []string{"tag", "inputs.mode"},
	}, of(node["entityId"]))

	// A GPU configuration takes the device model of the suggestion, which is not a change.
	gpu := made("gpu", "session", map[string]any{"imageId": w.Image, "resources": []any{slot("cpu", "1"), slot("cuda.device", "1")}}, []any{},
		configuration("h100", map[string]any{"type": "named", "device_model_ids": []any{model}}, map[string]any{}))
	got = post("user", "/v2/sessions", map[string]any{"project_id": w.Project, "name": "gpu", "recipe": map[string]any{"recipe_id": gpu}})
	wantStatus(t, "gpu", got, http.StatusCreated)
	require.Empty(t, of(got.body["id"]).changed)
	var asked uuid.UUID
	w.Scan(t, &asked, `SELECT device_model_id FROM kernel_groups WHERE session_id = @id`, pgx.NamedArgs{"id": got.body["id"]})
	require.Equal(t, model, asked)

	refused := func(name string, status int, input map[string]any, contains string) {
		input["project_id"], input["name"] = w.Project, name
		r := post("user", "/v2/sessions", input)
		require.Equal(t, status, r.status, "%s: %v", name, r.body)
		require.Contains(t, text(r.body), contains, name)
		for _, secret := range []string{folder.String(), "secret-folder", hidden.String()} {
			require.NotContains(t, text(r.body), secret, name)
		}
	}
	using := func(recipeID string) map[string]any { return map[string]any{"recipe_id": recipeID} }
	refused("too-large", http.StatusBadRequest, map[string]any{
		"recipe": using(plain), "resources": []any{map[string]any{"slot_name": "cpu", "quantity": "1000"}},
	}, "over-node")
	refused("hidden-group", http.StatusBadRequest, map[string]any{"recipe": using(plain), "resource_group_id": hidden}, "no combination")
	refused("template", http.StatusBadRequest, map[string]any{"recipe": using(plain), "session_template_id": uuid.Must(uuid.NewV7())}, "session template")
	deployment := made("deployment", "deployment", map[string]any{}, []any{}, configuration("cpu", cpu, map[string]any{}))
	refused("kind", http.StatusBadRequest, map[string]any{"recipe": using(deployment)}, "kind")

	// A folder the caller cannot read, as the default of an input or as a value of the user.
	mount := map[string]any{"mount_destination": "/home/work/data"}
	defaulted := made("defaulted", "session", common,
		[]any{map[string]any{"name": "data", "type": "vfolder", "default_vfolder_id": folder, "target": mount}},
		configuration("cpu", cpu, map[string]any{}))
	refused("default-folder", http.StatusForbidden, map[string]any{"recipe": using(defaulted)}, "")
	chosen := made("chosen", "session", common, []any{map[string]any{"name": "data", "type": "vfolder", "target": mount}},
		configuration("cpu", cpu, map[string]any{}))
	refused("chosen-folder", http.StatusForbidden,
		map[string]any{"recipe": map[string]any{"recipe_id": chosen, "inputs": map[string]any{"data": folder}}}, "")

	// An image the caller cannot read.
	var private uuid.UUID
	w.Scan(t, &private, `INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'secret-image', registry, project, 'secret', tag, namespace_id, architecture, config_digest, size_bytes, type, labels
		FROM images WHERE id = @id RETURNING id`, pgx.NamedArgs{"id": w.Image})
	unreadable := made("unreadable", "session", map[string]any{"imageId": private, "resources": []any{slot("cpu", "1")}}, []any{},
		configuration("cpu", cpu, map[string]any{}))
	refused("image", http.StatusBadRequest, map[string]any{"recipe": using(unreadable)}, "image")
	r := post("user", "/v2/sessions", map[string]any{"project_id": w.Project, "name": "image2", "recipe": using(unreadable)})
	require.NotContains(t, text(r.body), private.String())
	require.NotContains(t, text(r.body), "secret-image")

	w.Exec(t, `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = @id`, pgx.NamedArgs{"id": plain})
	refused("deleted", http.StatusConflict, map[string]any{"recipe": using(plain)}, "deleted")
}
