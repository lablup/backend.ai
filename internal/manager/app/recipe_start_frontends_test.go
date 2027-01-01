package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// recipeFrontendEnv makes session recipes with a list of ingress frontends.
type recipeFrontendEnv struct{ sessionFrontendEnv }

// recipeOf makes a session recipe whose common settings have the list; a nil list leaves it out.
func (e recipeFrontendEnv) recipeOf(name string, items []any) string {
	common := map[string]any{"imageId": e.w.Image, "resources": []any{e.slot("cpu", "1")}}
	if items != nil {
		common["ingressFrontends"] = items
	}
	return e.made(name, "session", common, []any{}, e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
}

func (e recipeFrontendEnv) item(app string, group uuid.UUID) map[string]any {
	return map[string]any{"appName": app, "ingressGatewayGroupId": group}
}

// start starts a session from the recipe over REST; a nil list leaves ingress_frontends out.
func (e recipeFrontendEnv) start(name, recipeID string, items []any) reply {
	body := map[string]any{"project_id": e.w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipeID}}
	if items != nil {
		body["ingress_frontends"] = items
	}
	return e.post("user", "/v2/sessions", body)
}

func (e recipeFrontendEnv) started(name, recipeID string, items []any) string {
	e.t.Helper()
	r := e.start(name, recipeID, items)
	wantStatus(e.t, name, r, http.StatusCreated)
	return r.body["id"].(string)
}

// suggested is the number of combinations the recipe is suggested with.
func (e recipeFrontendEnv) suggested(recipeID string) int {
	e.t.Helper()
	r := e.post("user", "/v2/recipes/suggestions", map[string]any{"recipe_id": recipeID, "project_id": e.w.Project})
	wantStatus(e.t, "suggestions", r, http.StatusOK)
	return len(r.body["suggestions"].([]any))
}

// A session from a recipe keeps the groups of the list on its apps, each time, over both APIs,
// and the list of the request replaces that of the recipe.
func TestServerStartsASessionWithTheIngressFrontendsOfARecipe(t *testing.T) {
	t.Parallel()
	e := recipeFrontendEnv{newSessionFrontendEnv(t)}
	e.asProjectMember()
	kept := []string{"web " + e.allowed.String()}
	listed := e.recipeOf("listed", []any{e.item("web", e.allowed)})
	require.Equal(t, 1, e.suggested(listed))

	for _, name := range []string{"first", "second"} {
		id := e.started(name, listed, nil)
		require.Equal(t, kept, e.keptGroups(id), name)
		require.Empty(t, e.frontends(id), name)
		require.True(t, e.onAppStart(id), name)
	}
	r := e.gql(createSessionMutation, map[string]any{"input": map[string]any{
		"projectId": e.w.Project, "name": "graphql", "recipe": map[string]any{"recipeId": listed},
	}})
	require.Nil(t, r.body["errors"], e.text(r.body))
	require.Contains(t, e.text(r.body["data"]), `"ingressGatewayGroupId":"`+e.allowed.String()+`"`)

	// An empty list of the recipe is no address, also when an app is started.
	require.False(t, e.onAppStart(e.started("empty-recipe", e.recipeOf("empty", []any{}), nil)))

	// A list of the request, an empty one too, replaces that of the recipe.
	id := e.started("own", listed, []any{map[string]any{"app_name": "ttyd", "ingress_gateway_group_id": e.allowed}})
	require.Equal(t, []string{"ttyd " + e.allowed.String()}, e.keptGroups(id))
	id = e.started("none", listed, []any{})
	require.Empty(t, e.keptGroups(id))
	require.False(t, e.onAppStart(id))
	var changed []string
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT recipe_changed_fields FROM sessions WHERE id = $1`, id).Scan(&changed))
	require.Equal(t, []string{"ingressFrontends"}, changed)
}

// A recipe takes the group of an app alone, and a list the create refuses is saved, not
// suggested and refused with its reason.
func TestServerSuggestsNoSessionRecipeWhoseIngressFrontendsTheCreateRefuses(t *testing.T) {
	t.Parallel()
	e := recipeFrontendEnv{newSessionFrontendEnv(t)}
	e.asProjectMember()

	for field, value := range map[string]any{"subdomain": "mine", "port": 8443, "portEnforcement": "STRICT"} {
		item := e.item("web", e.allowed)
		item[field] = value
		r := e.post("admin", "/v2/recipes", map[string]any{
			"name": field, "kind": "session", "scope": map[string]any{"project_id": e.w.Project},
			"common_settings": map[string]any{"ingressFrontends": []any{item}}, "inputs": []any{},
			"configurations": []any{e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{})},
		})
		wantStatus(t, field, r, http.StatusBadRequest)
		require.Contains(t, e.text(r.body), "ingressFrontends.0."+field, field)
	}

	refused := func(name, recipeID, reason string) {
		t.Helper()
		require.Zero(t, e.suggested(recipeID), name)
		r := e.start(name, recipeID, nil)
		wantStatus(t, name, r, http.StatusBadRequest)
		require.Contains(t, e.text(r.body), reason, name)
	}
	// The recipes made below are entities of the graph, so the graph rows are not counted.
	before := e.left()[:4]
	refused("closed", e.recipeOf("closed", []any{e.item("web", e.closed)}), "do not both allow")
	refused("missing", e.recipeOf("missing", []any{e.item("none", e.allowed)}), "the session has no such app")
	refused("tcp", e.recipeOf("tcp", []any{e.item("db", e.allowed)}), "a TCP app")
	// A preopen port of the recipe is an app.
	preopen := e.made("preopen", "session", map[string]any{
		"imageId": e.w.Image, "resources": []any{e.slot("cpu", "1")}, "preopenPorts": []any{3000},
		"ingressFrontends": []any{e.item("3000", e.allowed)},
	}, []any{}, e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
	require.Equal(t, 1, e.suggested(preopen))

	deleted := e.recipeOf("deleted", []any{e.item("web", e.closed)})
	e.w.Exec(t, `DELETE FROM ingress_gateway_groups WHERE id = @id`, pgx.NamedArgs{"id": e.closed})
	refused("deleted", deleted, "deleted")
	require.Equal(t, before, e.left()[:4])
}
