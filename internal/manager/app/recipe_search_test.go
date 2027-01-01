package app_test

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/manager/app"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// The REST searches of recipes answer the results, counts and errors of the GraphQL ones,
// and neither shows the id of an image or a folder the caller may not read.
func TestServerSearchesRecipesOverRESTAsOverGraphQL(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	elsewhere := seed.NewProject(t, pool, seed.Project{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	seed.NewRole(t, pool, seed.Role{Scope: member.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	seed.NewRole(t, pool, seed.Role{Scope: singletons.Public, Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member})

	text := func(v any) string {
		b, err := json.Marshal(v, json.Deterministic(true))
		require.NoError(t, err)
		return string(b)
	}
	id := func(q string, args ...any) string {
		var out uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(), q, args...).Scan(&out))
		return out.String()
	}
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

	create := func(name string, scope, common map[string]any, inputs []any) {
		body := map[string]any{
			"name": name, "kind": "session", "scope": scope, "common_settings": common, "inputs": inputs,
			"configurations": []any{map[string]any{"name": "cpu", "settings": map[string]any{"imageId": secret}, "device_condition": map[string]any{"type": "cpu"}}},
		}
		wantStatus(t, name, as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/v2/recipes", text(body)), http.StatusCreated)
	}
	inProject := map[string]any{"project_id": project.String()}
	data := []any{map[string]any{"name": "data", "type": "vfolder", "default_vfolder_id": folder,
		"target": map[string]any{"mount_destination": "/home/work/data"}}}
	create("a", inProject, map[string]any{"imageId": shared}, data)
	create("b", inProject, map[string]any{}, []any{})
	create("c", map[string]any{"project_id": elsewhere.String()}, map[string]any{}, []any{})
	create("public", map[string]any{"public": true}, map[string]any{}, []any{})
	create("own", map[string]any{"user_id": member.String()}, map[string]any{}, []any{})

	rest := func(token, path string, body map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+app.APIPrefix+"/v2/recipes"+path, text(body))
	}
	graphql := func(token, q string) reply {
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", text(map[string]any{"query": q}))
		wantStatus(t, q, r, http.StatusOK)
		return r
	}
	type found struct {
		names []any
		total any
	}
	ofREST := func(token, path string, body map[string]any) found {
		got := rest(token, path, body)
		wantStatus(t, path, got, http.StatusOK)
		require.NotContains(t, text(got.body), secret)
		require.NotContains(t, text(got.body), folder)
		out := found{names: []any{}, total: got.body["total_count"]}
		for _, v := range got.body["items"].([]any) {
			out.names = append(out.names, v.(map[string]any)["name"])
		}
		return out
	}
	ofGraphQL := func(token, field, args string) found {
		got := graphql(token, `{ `+field+args+` { totalCount items { name } } }`)
		require.Nil(t, got.body["errors"], text(got.body))
		page := got.body["data"].(map[string]any)[field].(map[string]any)
		out := found{names: []any{}, total: page["totalCount"]}
		for _, v := range page["items"].([]any) {
			out.names = append(out.names, v.(map[string]any)["name"])
		}
		return out
	}

	byName := []any{map[string]any{"name": "asc"}}
	scope := `scope: {projectIds: ["` + project.String() + `"]}`
	for _, c := range []struct {
		token, path, field, args string
		body                     map[string]any
		want                     []any
		total                    float64
	}{
		{"admin", "/search", "adminRecipes", `(orderBy: [{name: ASC}])`,
			map[string]any{"order_by": byName}, []any{"a", "b", "c", "own", "public"}, 5},
		{"admin", "/search", "adminRecipes", `(filter: {OR: [{name: {equals: "c"}}, {scopeType: {equals: PUBLIC}}]}, orderBy: [{name: DESC}])`,
			map[string]any{
				"filter":   map[string]any{"OR": []any{map[string]any{"name": map[string]any{"equals": "c"}}, map[string]any{"scope_type": map[string]any{"equals": "public"}}}},
				"order_by": []any{map[string]any{"name": "desc"}},
			}, []any{"public", "c"}, 2},
		{"user", "/scoped/search", "scopedRecipes", `(` + scope + `, orderBy: [{name: ASC}], limit: 1, offset: 1)`,
			map[string]any{"scope": map[string]any{"project_ids": []any{project.String()}}, "order_by": byName, "limit": 1, "offset": 1},
			[]any{"b"}, 2},
		{"user", "/my/search", "myRecipes", `(filter: {kind: {in: [SESSION]}})`,
			map[string]any{"filter": map[string]any{"kind": map[string]any{"in": []any{"session"}}}}, []any{"own"}, 1},
		{"user", "/public/search", "publicRecipes", `(filter: {state: {equals: READY}})`,
			map[string]any{"filter": map[string]any{"state": map[string]any{"equals": "ready"}}}, []any{"public"}, 1},
	} {
		got := ofREST(c.token, c.path, c.body)
		require.Equal(t, found{names: c.want, total: c.total}, got, c.path)
		require.Equal(t, got, ofGraphQL(c.token, c.field, c.args), c.path)
	}

	both := `scope: {projectIds: ["` + project.String() + `", "` + elsewhere.String() + `"]}`
	for _, c := range []struct {
		name, path, q string
		body          map[string]any
		status        int
	}{
		{"the top-level search by a member", "/search", `adminRecipes`, map[string]any{}, http.StatusForbidden},
		{"a project of others", "/scoped/search", `scopedRecipes(` + both + `)`,
			map[string]any{"scope": map[string]any{"project_ids": []any{project.String(), elsewhere.String()}}}, http.StatusForbidden},
		{"a page too large", "/my/search", `myRecipes(limit: 100000)`, map[string]any{"limit": 100000}, http.StatusBadRequest},
	} {
		got := rest("user", c.path, c.body)
		require.Equal(t, c.status, got.status, "%s: %v", c.name, got.body)
		answer := text(graphql("user", `{ `+c.q+` { totalCount } }`).body)
		require.Contains(t, answer, text(got.body["error_code"]), c.name)
		require.Contains(t, answer, text(got.body["msg"]), c.name)
		for _, hidden := range []string{secret, folder} {
			require.NotContains(t, answer+text(got.body), hidden, c.name)
		}
	}

	for path, field := range map[string]string{
		"/search": "adminRecipes(", "/scoped/search": "scopedRecipes(" + scope + ", ",
		"/my/search": "myRecipes(", "/public/search": "publicRecipes(",
	} {
		body := map[string]any{"filter": map[string]any{"state": map[string]any{}}}
		if path == "/scoped/search" {
			body["scope"] = map[string]any{"project_ids": []any{project.String()}}
		}
		token := "user"
		if path == "/search" {
			token = "admin"
		}
		got := rest(token, path, body)
		require.Equal(t, http.StatusBadRequest, got.status, "%s: %v", path, got.body)
		answer := text(graphql(token, `{ `+field+`filter: {state: {}}) { totalCount } }`).body)
		require.Contains(t, answer, text(got.body["error_code"]), path)
		require.Contains(t, answer, text(got.body["msg"]), path)
	}

	// The revisions of a search show the image the member reads and neither of the others.
	answer := graphql("user", `{ scopedRecipes(`+scope+`) { items { currentRevision { images { path image { entityId } }
		configurations { images { path image { entityId } } } inputs { defaultVfolder { entityId } } } } } }`)
	require.Nil(t, answer.body["errors"], text(answer.body))
	require.Contains(t, text(answer.body), shared)
	require.NotContains(t, text(answer.body), secret)
	require.NotContains(t, text(answer.body), folder)
}
