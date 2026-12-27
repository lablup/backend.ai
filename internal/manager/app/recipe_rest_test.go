package app_test

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// A project administrator creates and reads a recipe over REST, with the checks and the
// stored values of GraphQL.
func TestServerServesARecipeOverREST(t *testing.T) {
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	projectAdmin := seed.NewUser(t, pool, seed.User{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	other := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{projectAdmin}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: recipe.Type(), Perm: rbac.PermissionCreate},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: projectAdmin})

	id := func(q string, args ...any) string {
		var out uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(), q, args...).Scan(&out))
		return out.String()
	}
	model := func(name string) string {
		return id(`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`, name)
	}
	h100, a100 := model("H100"), model("A100")

	text := func(v any) string {
		b, err := json.Marshal(v, json.Deterministic(true))
		require.NoError(t, err)
		return string(b)
	}
	post := func(token string, body map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+app.APIPrefix+"/v2/recipes", text(body))
	}
	get := func(token, recipeID string) reply {
		return as(t, token).do(http.MethodGet, base+app.APIPrefix+"/v2/recipes/"+recipeID, "")
	}
	// body is a recipe of the scope with a configuration for H100 and one for A100.
	body := func(name string, scope map[string]any) map[string]any {
		configuration := func(name, tag, id string) map[string]any {
			return map[string]any{"name": name, "settings": map[string]any{"tag": tag},
				"device_condition": map[string]any{"type": "named", "device_model_ids": []string{id}}}
		}
		return map[string]any{
			"name": name, "kind": "session", "scope": scope,
			"common_settings": map[string]any{"resources": []any{map[string]any{"slotName": "cuda.device", "quantity": "1"}}},
			"inputs":          []any{map[string]any{"name": "mode", "type": "text", "default": "fast", "target": map[string]any{"environ": "MODE"}}},
			"configurations":  []any{configuration("h100", "fp8", h100), configuration("a100", "bf16", a100)},
		}
	}
	inProject := map[string]any{"project_id": project.String()}

	made := post("user", body("vllm", inProject))
	wantStatus(t, "create", made, http.StatusCreated)
	read := get("user", made.body["id"].(string))
	wantStatus(t, "get", read, http.StatusOK)
	require.Equal(t, made.body, read.body)
	require.Equal(t, "project", read.body["scope_type"])
	revision := read.body["current_revision"].(map[string]any)
	configurations := revision["configurations"].([]any)
	require.Len(t, configurations, 2)
	for i, want := range []struct{ name, model string }{{"h100", h100}, {"a100", a100}} {
		c := configurations[i].(map[string]any)
		require.Equal(t, want.name, c["name"])
		require.Contains(t, text(c["device_condition"]), want.model)
	}
	supports := revision["device_supports"].([]any)
	require.Len(t, supports, 2)
	for _, s := range supports {
		require.Equal(t, "unverified", s.(map[string]any)["status"])
	}

	wantStatus(t, "public by a member", post("user", body("public", map[string]any{"public": true})), http.StatusForbidden)
	personal := post("admin", body("personal", map[string]any{"user_id": other.String()}))
	wantStatus(t, "personal of another", personal, http.StatusCreated)
	wantStatus(t, "read of another", get("user", personal.body["id"].(string)), http.StatusForbidden)

	// The same input wrong in the same way is the same error over both APIs.
	graphql := func(token string, input map[string]any) reply {
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", text(map[string]any{
			"query":     `mutation ($input: CreateRecipeInput!) { createRecipe(input: $input) { entityId } }`,
			"variables": map[string]any{"input": input},
		}))
		wantStatus(t, "graphql", r, http.StatusOK)
		return r
	}
	gqlBody := func(name string, common, override map[string]any, scope map[string]any) map[string]any {
		return map[string]any{
			"name": name, "kind": "SESSION", "scope": scope, "commonSettings": common,
			"configurations": []any{map[string]any{"name": "cpu", "settings": override, "deviceCondition": map[string]any{"type": "CPU"}}},
		}
	}
	restBody := func(name string, common, override map[string]any, scope map[string]any) map[string]any {
		return map[string]any{
			"name": name, "kind": "session", "scope": scope, "common_settings": common,
			"configurations": []any{map[string]any{"name": "cpu", "settings": override, "device_condition": map[string]any{"type": "cpu"}}},
		}
	}
	public := map[string]any{"public": true}
	mount := map[string]any{"mounts": []any{map[string]any{"vfolderId": uuid.Must(uuid.NewV7()).String()}}}
	for name, c := range map[string]struct {
		common, override, scope map[string]any
	}{
		"a field a recipe does not take": {map[string]any{"name": "n"}, nil, public},
		"a folder in a configuration":    {map[string]any{}, mount, public},
		"public false":                   {map[string]any{}, nil, map[string]any{"public": false}},
		"an image that does not exist":   {map[string]any{"imageId": uuid.Must(uuid.NewV7()).String()}, nil, public},
	} {
		got := post("admin", restBody(name, c.common, c.override, c.scope))
		require.Equal(t, http.StatusBadRequest, got.status, "%s: %v", name, got.body)
		require.Contains(t, text(graphql("admin", gqlBody(name, c.common, c.override, c.scope)).body), text(got.body["msg"]), name)
		require.Contains(t, text(graphql("admin", gqlBody(name, c.common, c.override, c.scope)).body), text(got.body["error_code"]), name)
	}

	// A required field left out or null is a 4xx.
	for _, path := range [][]string{
		{"name"}, {"kind"}, {"scope"}, {"common_settings"}, {"configurations"},
		{"configurations", "name"}, {"configurations", "device_condition"}, {"inputs", "target"}, {"inputs", "type"},
	} {
		for _, null := range []bool{false, true} {
			b := body("required", inProject)
			at := b
			if len(path) == 2 {
				at = b[path[0]].([]any)[0].(map[string]any)
			}
			if field := path[len(path)-1]; null {
				at[field] = nil
			} else {
				delete(at, field)
			}
			got := post("user", b)
			require.Equal(t, http.StatusBadRequest, got.status, "%v null %v: %v", path, null, got.body)
		}
	}

	// Settings left out, empty and null are stored as GraphQL stores them.
	stored := func(name string) string {
		var out string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT v.common_settings::text || v.inputs::text || c.settings::text
			FROM recipes r JOIN recipe_revisions v ON v.recipe_id = r.id JOIN recipe_configurations c ON c.revision_id = v.id
			WHERE r.name = $1`, name).Scan(&out))
		return out
	}
	for name, c := range map[string]struct{ common, settings map[string]any }{
		"left out": {map[string]any{}, map[string]any{}},
		"empty":    {map[string]any{"preopenPorts": []any{}, "environ": []any{}}, map[string]any{"settings": map[string]any{}}},
		"null":     {map[string]any{"preopenPorts": nil}, map[string]any{"settings": nil}},
	} {
		for api, g := range map[string]struct{ kind, common, condition, conditionType string }{
			"rest":    {"session", "common_settings", "device_condition", "cpu"},
			"graphql": {"SESSION", "commonSettings", "deviceCondition", "CPU"},
		} {
			configuration := map[string]any{"name": "cpu", g.condition: map[string]any{"type": g.conditionType}}
			maps.Copy(configuration, c.settings)
			b := map[string]any{
				"name": name + " " + api, "kind": g.kind, "scope": public, g.common: c.common,
				"inputs":         []any{map[string]any{"name": "mode", "type": map[string]string{"rest": "text", "graphql": "TEXT"}[api], "default": nil, "target": map[string]any{"environ": "MODE"}}},
				"configurations": []any{configuration},
			}
			if api == "rest" {
				wantStatus(t, name, post("admin", b), http.StatusCreated)
			} else {
				require.NotContains(t, text(graphql("admin", b).body), `"errors"`, name)
			}
		}
		require.Equal(t, stored(name+" graphql"), stored(name+" rest"), name)
	}

	// The answer names no image and no folder, which the READ of the recipe does not give.
	image := id(`WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('cr', 'https://cr.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'secret-image', 'cr.example.com', 'lib', 'i', 't', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n RETURNING id`)
	folder := id(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('secret-folder', $1, '/mnt/secret', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, project.UUID())
	b := body("referring", inProject)
	b["common_settings"].(map[string]any)["imageId"] = image
	b["configurations"].([]any)[1].(map[string]any)["settings"] = map[string]any{"imageId": image}
	b["inputs"] = []any{map[string]any{"name": "data", "type": "vfolder", "default_vfolder_id": folder,
		"target": map[string]any{"mount_destination": "/home/work/data"}}}
	referring := post("admin", b)
	wantStatus(t, "referring", referring, http.StatusCreated)
	read = get("user", referring.body["id"].(string))
	wantStatus(t, "read of referring", read, http.StatusOK)
	for _, hidden := range []string{image, folder, "secret-image", "secret-folder"} {
		require.NotContains(t, text(read.body), hidden)
	}
}
