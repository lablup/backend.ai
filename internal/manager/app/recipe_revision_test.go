package app_test

import (
	"encoding/json/v2"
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

// A project administrator adds, lists and activates revisions over REST and GraphQL with the
// same results and errors.
func TestServerServesRecipeRevisions(t *testing.T) {
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	projectAdmin := seed.NewUser(t, pool, seed.User{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	other := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{projectAdmin}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: recipe.Type(), Perm: rbac.PermissionCreate},
		{On: recipe.Type(), Perm: rbac.PermissionUpdate}, {On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: projectAdmin})

	id := func(q string, args ...any) string {
		var out uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(), q, args...).Scan(&out))
		return out.String()
	}
	text := func(v any) string {
		b, err := json.Marshal(v, json.Deterministic(true))
		require.NoError(t, err)
		return string(b)
	}
	post := func(token, path string, body map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+app.APIPrefix+"/v2/recipes"+path, text(body))
	}
	graphql := func(token, query string, variables map[string]any) reply {
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", text(map[string]any{"query": query, "variables": variables}))
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	data := func(r reply, field string) map[string]any {
		require.Nil(t, r.body["errors"], text(r.body))
		return r.body["data"].(map[string]any)[field].(map[string]any)
	}

	const addMutation = `mutation ($id: UUID!, $input: AddRecipeRevisionInput!) { addRecipeRevision(id: $id, input: $input) {
		id fieldId revisionNumber createdAt commonSettings images { path } configurations { name } } }`
	const activateMutation = `mutation ($id: UUID!, $input: ActivateRecipeRevisionInput!) { activateRecipeRevision(id: $id, input: $input) {
		currentRevision { fieldId } } }`
	const listQuery = `query ($id: UUID!) { recipe(id: $id) { revisions(orderBy: [{revisionNumber: ASC}]) {
		totalCount items { fieldId revisionNumber createdAt commonSettings images { path deleted image { entityId } } } } } }`

	// settings are those of a revision of one CPU configuration, in the form of each API.
	settings := func(rest bool, tag string, more map[string]any) map[string]any {
		common := map[string]any{"tag": tag}
		for k, v := range more {
			common[k] = v
		}
		if rest {
			return map[string]any{"common_settings": common, "configurations": []any{
				map[string]any{"name": "cpu", "device_condition": map[string]any{"type": "cpu"}},
			}}
		}
		return map[string]any{"commonSettings": common, "configurations": []any{
			map[string]any{"name": "cpu", "deviceCondition": map[string]any{"type": "CPU"}},
		}}
	}
	create := func(token, name string, scope map[string]any) string {
		body := settings(true, "first", nil)
		body["name"], body["kind"], body["scope"] = name, "session", scope
		made := post(token, "", body)
		wantStatus(t, name, made, http.StatusCreated)
		return made.body["id"].(string)
	}
	inProject := map[string]any{"project_id": project.String()}
	recipeID := create("user", "revised", inProject)
	current := func(recipeID string) string {
		return id(`SELECT current_revision_id FROM recipes WHERE id = $1`, recipeID)
	}
	first := current(recipeID)
	before := graphql("user", `query ($id: UUID!) { recipe(id: $id) { currentRevision { id } } }`, map[string]any{"id": recipeID})
	firstNode := data(before, "recipe")["currentRevision"].(map[string]any)["id"].(string)

	// Each API adds a revision and answers it in the same way.
	rest := post("user", "/"+recipeID+"/revisions", settings(true, "second", nil))
	wantStatus(t, "add", rest, http.StatusCreated)
	require.EqualValues(t, 2, rest.body["revision_number"])
	require.Equal(t, rest.body["id"], current(recipeID))
	added := data(graphql("user", addMutation, map[string]any{"id": recipeID, "input": settings(false, "second", nil)}), "addRecipeRevision")
	require.EqualValues(t, 3, added["revisionNumber"])
	require.Equal(t, added["fieldId"], current(recipeID))
	require.Equal(t, text(added["commonSettings"]), text(rest.body["common_settings"]))

	// A previous revision is still read by its node id.
	node := data(graphql("user", `query ($id: ID!) { node(id: $id) { ... on RecipeRevision { fieldId revisionNumber } } }`,
		map[string]any{"id": firstNode}), "node")
	require.Equal(t, first, node["fieldId"])

	// Both APIs list the same revisions.
	listed := post("user", "/"+recipeID+"/revisions/search", map[string]any{"order_by": []any{map[string]any{"revision_number": "asc"}}})
	wantStatus(t, "list", listed, http.StatusOK)
	of := data(graphql("user", listQuery, map[string]any{"id": recipeID}), "recipe")["revisions"].(map[string]any)
	require.EqualValues(t, 3, listed.body["total_count"])
	require.EqualValues(t, 3, of["totalCount"])
	for i, v := range of["items"].([]any) {
		g, r := v.(map[string]any), listed.body["items"].([]any)[i].(map[string]any)
		require.Equal(t, g["fieldId"], r["id"])
		require.EqualValues(t, g["revisionNumber"], r["revision_number"])
		require.Equal(t, g["createdAt"], r["created_at"])
		require.Equal(t, text(g["commonSettings"]), text(r["common_settings"]))
	}
	filtered := post("user", "/"+recipeID+"/revisions/search", map[string]any{"filter": map[string]any{"revision_number": map[string]any{"equals": 1}}})
	wantStatus(t, "filter", filtered, http.StatusOK)
	require.Equal(t, first, filtered.body["items"].([]any)[0].(map[string]any)["id"])

	// Each API makes an earlier revision current.
	activated := post("user", "/"+recipeID+"/activate-revision", map[string]any{"revision_id": first})
	wantStatus(t, "activate", activated, http.StatusOK)
	require.Equal(t, first, activated.body["current_revision_id"])
	second := rest.body["id"].(string)
	got := data(graphql("user", activateMutation, map[string]any{"id": recipeID, "input": map[string]any{"revisionId": second}}), "activateRecipeRevision")
	require.Equal(t, second, got["currentRevision"].(map[string]any)["fieldId"])

	// The same refusal is the same error over both APIs.
	same := func(step string, status int, r, g reply) {
		wantStatus(t, step, r, status)
		require.Contains(t, text(g.body), text(r.body["error_code"]), step)
		require.Contains(t, text(g.body), text(r.body["msg"]), step)
	}
	otherRecipe := create("admin", "personal", map[string]any{"user_id": other.String()})
	missing := uuid.Must(uuid.NewV7()).String()
	wrong := map[string]any{"imageId": uuid.Must(uuid.NewV7()).String()}
	add := func(token, recipeID string, more map[string]any) (reply, reply) {
		return post(token, "/"+recipeID+"/revisions", settings(true, "x", more)),
			graphql(token, addMutation, map[string]any{"id": recipeID, "input": settings(false, "x", more)})
	}
	activate := func(token, recipeID, revision string) (reply, reply) {
		return post(token, "/"+recipeID+"/activate-revision", map[string]any{"revision_id": revision}),
			graphql(token, activateMutation, map[string]any{"id": recipeID, "input": map[string]any{"revisionId": revision}})
	}
	list := func(token, recipeID string) (reply, reply) {
		return post(token, "/"+recipeID+"/revisions/search", map[string]any{}),
			graphql(token, listQuery, map[string]any{"id": recipeID})
	}
	r, g := add("admin", recipeID, wrong)
	same("an image that does not exist", http.StatusBadRequest, r, g)
	r, g = activate("user", recipeID, current(otherRecipe))
	same("a revision of another recipe", http.StatusNotFound, r, g)
	for name, target := range map[string]string{"another's": otherRecipe, "missing": missing} {
		r, g = add("user", target, nil)
		same(name+" add", http.StatusForbidden, r, g)
		r, g = activate("user", target, first)
		same(name+" activate", http.StatusForbidden, r, g)
		// GraphQL lists the revisions under the recipe, whose READ refuses first.
		r, g = list("user", target)
		wantStatus(t, name+" list", r, http.StatusForbidden)
		require.Equal(t, "recipe_search_forbidden", r.body["error_code"])
		require.Contains(t, text(g.body), "recipe_read_forbidden")
		require.NotContains(t, text(r.body), target, name)
		require.NotContains(t, text(r.body), "personal", name)
	}
	r, g = add("admin", missing, nil)
	same("a missing recipe", http.StatusNotFound, r, g)
	r, g = list("admin", missing)
	wantStatus(t, "list of a missing recipe", r, http.StatusNotFound)
	require.Contains(t, text(g.body), "recipe_read_not-found")

	// An image the caller may not read is refused, and its id is in no answer.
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
	r, g = add("user", recipeID, map[string]any{"imageId": secret})
	same("an unreadable image", http.StatusForbidden, r, g)
	require.NotContains(t, text(r.body), secret)
	require.NotContains(t, text(g.body), "secret-image")
	r, g = add("admin", recipeID, map[string]any{"imageId": secret})
	wantStatus(t, "add the secret image", r, http.StatusCreated)
	require.Contains(t, text(r.body), secret)
	require.Nil(t, g.body["errors"], text(g.body))
	r, g = list("user", recipeID)
	wantStatus(t, "list with a secret image", r, http.StatusOK)
	require.Nil(t, g.body["errors"], text(g.body))
	require.NotContains(t, text(r.body), secret)
	require.NotContains(t, text(g.body), secret)
	require.Contains(t, text(r.body), `"image_id":null`)

	// A deleted recipe takes no revision.
	_, err := pool.Exec(t.Context(), `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, recipeID)
	require.NoError(t, err)
	r, g = add("user", recipeID, nil)
	same("add to a deleted recipe", http.StatusConflict, r, g)
	r, g = activate("user", recipeID, first)
	same("activate in a deleted recipe", http.StatusConflict, r, g)
	require.NotContains(t, strings.ToLower(text(r.body)), "secret")

	// Every write of both APIs, refused or not, is in the audit log: one record for each API.
	for _, c := range []struct {
		action, status, entity string
		count                  int
	}{
		{"add_recipe_revision", "success", recipeID, 4},
		{"add_recipe_revision", "denied", otherRecipe, 2},
		{"add_recipe_revision", "denied", recipeID, 2},
		{"add_recipe_revision", "error", recipeID, 4},
		{"activate_recipe_revision", "success", recipeID, 2},
		{"activate_recipe_revision", "denied", otherRecipe, 2},
		{"activate_recipe_revision", "error", recipeID, 4},
	} {
		var n int
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = $1 AND status = $2 AND entity_id = $3`,
			c.action, c.status, c.entity).Scan(&n))
		require.Equal(t, c.count, n, "%s %s %s", c.action, c.status, c.entity)
	}
}
