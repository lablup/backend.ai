package app_test

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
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
	// ofRevision reads a path below a revision: "", "/configurations" or "/device-supports".
	ofRevision := func(token, revisionID, below string) reply {
		return as(t, token).do(http.MethodGet, base+app.APIPrefix+"/v2/recipe-revisions/"+revisionID+below, "")
	}
	below := []string{"", "/configurations", "/device-supports"}
	// revisionOf reads the revision, its configurations and its device supports as one object.
	revisionOf := func(token string, recipeBody map[string]any) map[string]any {
		out := map[string]any{}
		for _, b := range below {
			got := ofRevision(token, recipeBody["current_revision_id"].(string), b)
			wantStatus(t, token+" "+b, got, http.StatusOK)
			maps.Copy(out, got.body)
		}
		return out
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
	revision := revisionOf("user", read.body)
	require.Equal(t, read.body["current_revision_id"], revision["id"])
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

	// The three reads of the revision answer what GraphQL answers.
	answer := as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/admin/gql", text(map[string]any{"query": `{ recipe(id: "` + read.body["id"].(string) + `") {
		currentRevision { fieldId revisionNumber createdAt commonSettings images { path }
		inputs { name type required options default target { environ mountDestination runtimeVariantPresetId } }
		configurations { fieldId name order settings images { path } deviceCondition { type deviceModelIds deviceModels { entityId } } }
		deviceSupports { fieldId status configurationId deviceModel { entityId } reason } } } }`}))
	wantStatus(t, "graphql revision", answer, http.StatusOK)
	require.Nil(t, answer.body["errors"], text(answer.body))
	gql := answer.body["data"].(map[string]any)["recipe"].(map[string]any)["currentRevision"].(map[string]any)
	require.Equal(t, gql["fieldId"], revision["id"])
	require.EqualValues(t, gql["revisionNumber"], revision["revision_number"])
	require.Equal(t, gql["createdAt"], revision["created_at"])
	require.Equal(t, text(gql["commonSettings"]), text(revision["common_settings"]))
	require.Empty(t, gql["images"])
	require.Empty(t, revision["images"])
	input := revision["inputs"].([]any)[0].(map[string]any)
	gqlInputItem := gql["inputs"].([]any)[0].(map[string]any)
	require.Equal(t, strings.ToLower(gqlInputItem["type"].(string)), input["type"])
	for _, f := range []string{"name", "required", "options", "default"} {
		require.Equal(t, gqlInputItem[f], input[f], f)
	}
	require.Equal(t, gqlInputItem["target"].(map[string]any)["environ"], input["target"].(map[string]any)["environ"])
	for i, v := range gql["configurations"].([]any) {
		g, r := v.(map[string]any), configurations[i].(map[string]any)
		require.Equal(t, g["fieldId"], r["id"])
		require.Equal(t, g["name"], r["name"])
		require.EqualValues(t, g["order"], r["order"])
		require.Equal(t, text(g["settings"]), text(r["settings"]))
		require.Empty(t, r["images"])
		condition, rest := g["deviceCondition"].(map[string]any), r["device_condition"].(map[string]any)
		require.Equal(t, strings.ToLower(condition["type"].(string)), rest["type"])
		require.Equal(t, condition["deviceModelIds"], rest["device_model_ids"])
		require.Equal(t, condition["deviceModels"].([]any)[0].(map[string]any)["entityId"], condition["deviceModelIds"].([]any)[0])
	}
	require.Len(t, gql["deviceSupports"], len(supports))
	for i, v := range gql["deviceSupports"].([]any) {
		g, r := v.(map[string]any), supports[i].(map[string]any)
		require.Equal(t, g["fieldId"], r["id"])
		require.Equal(t, strings.ToLower(g["status"].(string)), r["status"])
		require.Equal(t, g["configurationId"], r["configuration_id"])
		require.Equal(t, g["deviceModel"].(map[string]any)["entityId"], r["device_model_id"])
		require.Equal(t, g["reason"], r["reason"])
	}

	// Without the READ of the recipe every read of its revision is refused, as for an id of no
	// revision, and the answer holds neither an id nor a name.
	hidden := get("admin", personal.body["id"].(string))
	wantStatus(t, "personal by admin", hidden, http.StatusOK)
	of := revisionOf("admin", hidden.body)
	for _, b := range below {
		refused := ofRevision("user", of["id"].(string), b)
		require.Equal(t, http.StatusBadRequest, refused.status, "%s: %v", b, refused.body)
		missing := ofRevision("user", uuid.Must(uuid.NewV7()).String(), b)
		require.Equal(t, refused.status, missing.status, b)
		require.Equal(t, refused.body["error_code"], missing.body["error_code"], b)
		require.Equal(t, refused.body["msg"], missing.body["msg"], b)
		wantStatus(t, "missing"+b, ofRevision("admin", uuid.Must(uuid.NewV7()).String(), b), http.StatusNotFound)
		for _, secret := range []any{of["id"], hidden.body["id"], "personal", "h100", "a100", of["configurations"].([]any)[0].(map[string]any)["id"]} {
			require.NotContains(t, text(refused.body), secret, b)
		}
	}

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

	// The new length limits of the input are refused alike, at the same field.
	for name, c := range map[string]struct{ target map[string]any }{
		"an empty environ":           {map[string]any{"environ": ""}},
		"an empty mount destination": {map[string]any{"mountDestination": ""}},
		"a long mount destination":   {map[string]any{"mountDestination": "/" + strings.Repeat("a", 1024)}},
	} {
		rest := map[string]any{}
		for k, v := range c.target {
			rest[map[string]string{"environ": "environ", "mountDestination": "mount_destination"}[k]] = v
		}
		restInput := restBody("limit", map[string]any{}, nil, public)
		restInput["inputs"] = []any{map[string]any{"name": "a", "type": "text", "target": rest}}
		gqlInput := gqlBody("limit", map[string]any{}, nil, public)
		gqlInput["inputs"] = []any{map[string]any{"name": "a", "type": "TEXT", "target": c.target}}
		got := post("admin", restInput)
		require.Equal(t, http.StatusBadRequest, got.status, "%s: %v", name, got.body)
		require.Equal(t, "request_validate_bad-request", got.body["error_code"], name)
		answer := text(graphql("admin", gqlInput).body)
		require.Contains(t, answer, `"request_validate_bad-request"`, name)
		for _, e := range got.body["data"].(map[string]any)["errors"].([]any) {
			field := e.(map[string]any)["field"].(string)
			require.Contains(t, answer, strings.ReplaceAll(field, "mount_destination", "mountDestination"), name)
			require.Contains(t, answer, `"rule":"`+e.(map[string]any)["rule"].(string)+`"`, name)
		}
	}
	gpus := map[string]any{"initialRevision": map[string]any{"resourceSlots": []any{map[string]any{"slotName": "cuda.device", "quantity": "65"}}}}
	for _, kind := range []string{"deployment", "model_deployment"} {
		restInput, gqlInput := restBody("gpus", gpus, nil, public), gqlBody("gpus", gpus, nil, public)
		restInput["kind"], gqlInput["kind"] = kind, strings.ToUpper(kind)
		got := post("admin", restInput)
		require.Equal(t, http.StatusBadRequest, got.status, "%s: %v", kind, got.body)
		answer := text(graphql("admin", gqlInput).body)
		require.Contains(t, answer, text(got.body["msg"]), kind)
		require.Contains(t, answer, text(got.body["error_code"]), kind)
	}

	// The references are those GraphQL answers to the same caller: the id of an image or a
	// folder only where the caller may read it.
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{projectAdmin}, Grants: []seed.Grant{
		{On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	namespace := id(`WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('cr', 'https://cr.example.com', 'docker') RETURNING id)
		INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id`)
	image := func(name string) string {
		return id(`INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
			VALUES ($1, 'cr.example.com', 'lib', $1, 't', $2, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}') RETURNING id`, name, namespace)
	}
	shared, secret := image("shared-image"), image("secret-image")
	require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ImageKind](uuid.MustParse(shared)).Runtime(), []entity.RuntimeID{project.Runtime()})
	}))
	folder := id(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('secret-folder', $1, '/mnt/secret', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, project.UUID())
	b := body("referring", inProject)
	b["common_settings"].(map[string]any)["imageId"] = shared
	b["configurations"].([]any)[1].(map[string]any)["settings"] = map[string]any{"imageId": secret}
	b["inputs"] = []any{map[string]any{"name": "data", "type": "vfolder", "default_vfolder_id": folder,
		"target": map[string]any{"mount_destination": "/home/work/data"}}}
	referring := post("admin", b)
	wantStatus(t, "referring", referring, http.StatusCreated)
	recipeID := referring.body["id"].(string)

	// references are the images of the common settings and of each configuration and the
	// default folder, in the REST form.
	ofREST := func(token string) string {
		got := get(token, recipeID)
		wantStatus(t, token, got, http.StatusOK)
		revision := revisionOf(token, got.body)
		out := []any{revision["images"]}
		for _, c := range revision["configurations"].([]any) {
			out = append(out, c.(map[string]any)["images"])
		}
		return text(append(out, revision["inputs"].([]any)[0].(map[string]any)["default_vfolder_id"]))
	}
	ofGraphQL := func(token string) string {
		got := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", text(map[string]any{"query": `{ recipe(id: "` + recipeID + `") {
			currentRevision { images { path deleted image { entityId } } inputs { defaultVfolder { entityId } }
			configurations { images { path deleted image { entityId } } } } } }`}))
		wantStatus(t, token, got, http.StatusOK)
		require.Nil(t, got.body["errors"], text(got.body))
		revision := got.body["data"].(map[string]any)["recipe"].(map[string]any)["currentRevision"].(map[string]any)
		entityID := func(node any) any {
			if node == nil {
				return nil
			}
			return node.(map[string]any)["entityId"]
		}
		images := func(list any) []any {
			out := []any{}
			for _, v := range list.([]any) {
				r := v.(map[string]any)
				out = append(out, map[string]any{"path": r["path"], "deleted": r["deleted"], "image_id": entityID(r["image"])})
			}
			return out
		}
		out := []any{images(revision["images"])}
		for _, c := range revision["configurations"].([]any) {
			out = append(out, images(c.(map[string]any)["images"]))
		}
		return text(append(out, entityID(revision["inputs"].([]any)[0].(map[string]any)["defaultVfolder"])))
	}
	for _, token := range []string{"admin", "user"} {
		require.Equal(t, ofGraphQL(token), ofREST(token), token)
	}
	for _, readable := range []string{shared, secret, folder} {
		require.Contains(t, ofREST("admin"), readable)
	}
	require.Contains(t, ofREST("user"), shared)
	for _, hidden := range []string{secret, folder} {
		require.NotContains(t, ofREST("user"), hidden)
		require.NotContains(t, text(revisionOf("user", get("user", recipeID).body)), hidden)
	}

	for _, q := range []string{`DELETE FROM images WHERE id = $1`, `DELETE FROM vfolders WHERE id = $1`} {
		_, err := pool.Exec(t.Context(), q, map[bool]string{true: secret, false: folder}[strings.Contains(q, "images")])
		require.NoError(t, err)
	}
	for _, token := range []string{"admin", "user"} {
		require.Equal(t, ofGraphQL(token), ofREST(token), "purged, "+token)
	}
	require.Contains(t, ofREST("admin"), `{"deleted":true,"image_id":null,"path":"imageId"}`)
}
