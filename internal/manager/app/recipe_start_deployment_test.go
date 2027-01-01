package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A deployment starts from a recipe and takes revisions from it over both APIs, and keeps the
// values of the deployment itself.
func TestServerStartsADeploymentFromARecipe(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	w, post, made, configuration, slot := e.w, e.post, e.made, e.configuration, e.slot
	seed.NewRole(t, e.pool, seed.Role{
		Scope: entity.NewID[entity.ProjectKind](w.Project).Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
		},
	})
	cpu := map[string]any{"type": "cpu"}
	common := map[string]any{"replicaCount": 2, "tags": []any{"r"}, "initialRevision": map[string]any{
		"imageId": w.Image, "resourceSlots": []any{slot("cpu", "1")},
	}}
	plain := made("plain", "deployment", common, []any{},
		configuration("first", cpu, map[string]any{}), configuration("second", cpu, map[string]any{}))
	var revision uuid.UUID
	w.Scan(t, &revision, `SELECT current_revision_id FROM recipes WHERE id = @id`, pgx.NamedArgs{"id": plain})

	// What a deployment and the revision it targets hold.
	type stored struct {
		group, configuration, revision string
		replicas                       int
		tags, changed                  []string
	}
	of := func(deploymentID any) stored {
		var out stored
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT d.resource_group_id::text, coalesce(v.recipe_configuration_id::text, ''),
			coalesce(v.recipe_revision_id::text, ''), d.replica_count, d.tags, v.recipe_changed_fields
			FROM deployments d JOIN deployment_revisions v ON v.id = d.target_revision_id WHERE d.id = $1`, deploymentID).
			Scan(&out.group, &out.configuration, &out.revision, &out.replicas, &out.tags, &out.changed))
		return out
	}
	graphql := func(query string, variables map[string]any) map[string]any {
		r := post("user", "/admin/gql", map[string]any{"query": query, "variables": variables})
		wantStatus(t, "graphql", r, http.StatusOK)
		require.Nil(t, r.body["errors"], e.text(r.body))
		return r.body["data"].(map[string]any)
	}

	// A project, a recipe and a name make the deployment of the first suggestion.
	got := post("user", "/v2/deployments", map[string]any{"project_id": w.Project, "name": "rest", "recipe": map[string]any{"recipe_id": plain}})
	wantStatus(t, "rest", got, http.StatusCreated)
	rest := got.body["id"].(string)
	first := of(rest)
	require.Equal(t, revision.String(), first.revision)
	require.Equal(t, e.configurationID(plain, "first"), first.configuration)
	require.Equal(t, 2, first.replicas)
	require.Equal(t, []string{"r"}, first.tags)
	require.Empty(t, first.changed)
	read := as(t, "user").do(http.MethodGet, e.base+app.APIPrefix+"/v2/deployment-revisions/"+got.body["target_revision_id"].(string), "")
	wantStatus(t, "read", read, http.StatusOK)
	require.Equal(t, plain, read.body["recipe_id"])
	require.Equal(t, revision.String(), read.body["recipe_revision_id"])
	require.Equal(t, first.configuration, read.body["recipe_configuration_id"])

	const fields = `recipe { entityId } recipeRevision { fieldId } recipeConfiguration { fieldId } recipeChangedFields`
	created := graphql(`mutation ($input: CreateDeploymentInput!) { createDeployment(input: $input) { entityId targetRevisionId } }`,
		map[string]any{"input": map[string]any{
			"projectId": w.Project, "name": "graphql", "replicaCount": 3,
			"recipe": map[string]any{"recipeId": plain, "configurationId": e.configurationID(plain, "second")},
		}})["createDeployment"].(map[string]any)
	second := of(created["entityId"])
	require.Equal(t, 3, second.replicas)
	require.Equal(t, []string{"replicaCount"}, second.changed)
	node := graphql(`query ($id: UUID!) { deploymentRevision(id: $id) { `+fields+` } }`,
		map[string]any{"id": created["targetRevisionId"]})["deploymentRevision"].(map[string]any)
	require.Equal(t, plain, node["recipe"].(map[string]any)["entityId"])
	require.Equal(t, revision.String(), node["recipeRevision"].(map[string]any)["fieldId"])
	require.Equal(t, e.configurationID(plain, "second"), node["recipeConfiguration"].(map[string]any)["fieldId"])

	// An added revision keeps the group of the deployment, though another one comes first, and
	// the values of the deployment stay.
	other := w.NewGroup(t, true)
	w.Exec(t, `UPDATE resource_groups SET name = 'aaa' WHERE id = @id`, pgx.NamedArgs{"id": other})
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ResourceGroupKind](other).Runtime(),
			[]entity.RuntimeID{entity.NewID[entity.ProjectKind](w.Project).Runtime()})
	}))
	w.GPUAgent(t, other, 1, "85899345920")
	moved := made("moved", "deployment", map[string]any{"replicaCount": 7, "tags": []any{"other"}, "initialRevision": common["initialRevision"]},
		[]any{}, configuration("cpu", cpu, map[string]any{}))
	added := func(revisionID any) (group, configurationID string) {
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT resource_group_id::text, recipe_configuration_id::text
			FROM deployment_revisions WHERE id = $1`, revisionID).Scan(&group, &configurationID))
		return group, configurationID
	}
	got = post("user", "/v2/deployments/"+rest+"/revisions", map[string]any{"activate": true, "recipe": map[string]any{"recipe_id": moved}})
	wantStatus(t, "add", got, http.StatusCreated)
	group, chosen := added(got.body["id"])
	require.Equal(t, first.group, group)
	require.Equal(t, e.configurationID(moved, "cpu"), chosen)
	viaGQL := graphql(`mutation ($id: UUID!, $input: AddDeploymentRevisionInput!) {
		addDeploymentRevision(deploymentId: $id, input: $input) { fieldId recipeChangedFields } }`,
		map[string]any{"id": rest, "input": map[string]any{"recipe": map[string]any{"recipeId": moved}, "environ": map[string]any{"A": "b"}}},
	)["addDeploymentRevision"].(map[string]any)
	require.NotEmpty(t, viaGQL["recipeChangedFields"])
	group, _ = added(viaGQL["fieldId"])
	require.Equal(t, first.group, group)
	after := of(rest)
	require.Equal(t, 2, after.replicas)
	require.Equal(t, []string{"r"}, after.tags)

	using := func(recipeID string) map[string]any { return map[string]any{"recipe_id": recipeID} }
	refused := func(name string, status int, input map[string]any, contains string) {
		input["project_id"], input["name"] = w.Project, name
		r := post("user", "/v2/deployments", input)
		require.Equal(t, status, r.status, "%s: %v", name, r.body)
		require.Contains(t, e.text(r.body), contains, name)
		for _, secret := range []string{e.folder.String(), "secret-folder", e.hidden.String()} {
			require.NotContains(t, e.text(r.body), secret, name)
		}
	}
	refused("no-group", http.StatusBadRequest, map[string]any{"initial_revision": map[string]any{}}, "resource_group_id")
	refused("too-large", http.StatusBadRequest, map[string]any{
		"recipe": using(plain), "initial_revision": map[string]any{"resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1000"}}},
	}, "over-node")
	session := made("session", "session", map[string]any{"imageId": w.Image}, []any{}, configuration("cpu", cpu, map[string]any{}))
	refused("kind", http.StatusBadRequest, map[string]any{"recipe": using(session)}, "kind")
	bare := made("bare", "deployment", map[string]any{"initialRevision": map[string]any{"resourceSlots": []any{slot("cpu", "1")}}}, []any{},
		configuration("cpu", cpu, map[string]any{}))
	refused("no-image", http.StatusBadRequest, map[string]any{"recipe": using(bare)}, "no image")
	mounted := made("mounted", "deployment", common, []any{map[string]any{
		"name": "data", "type": "vfolder", "default_vfolder_id": e.folder, "target": map[string]any{"mount_destination": "/home/work/data"},
	}}, configuration("cpu", cpu, map[string]any{}))
	refused("folder", http.StatusForbidden, map[string]any{"recipe": using(mounted)}, "")
	w.Exec(t, `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = @id`, pgx.NamedArgs{"id": plain})
	refused("deleted", http.StatusConflict, map[string]any{"recipe": using(plain)}, "deleted")
}

// A start the recipe cannot be read for is recorded as denied, and a resource group that does not
// allow the session type is told as the reason.
func TestServerTellsWhyARecipeStartIsRefused(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	w := e.w
	common := map[string]any{"imageId": w.Image, "resources": []any{e.slot("cpu", "1")}}
	recipeID := e.made("plain", "session", common, []any{}, e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
	start := func(name string) reply {
		return e.post("user", "/v2/sessions", map[string]any{"project_id": w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipeID}})
	}

	w.Exec(t, `UPDATE resource_groups SET allowed_session_types = '{batch}' WHERE id = @id`, pgx.NamedArgs{"id": w.Group})
	r := start("kind")
	require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
	require.Contains(t, e.text(r.body), "the resource group does not allow the session type interactive")

	// A recipe of a project the user has no role in.
	var domain, project uuid.UUID
	w.Scan(t, &domain, `SELECT domain_id FROM projects WHERE id = @id`, pgx.NamedArgs{"id": w.Project})
	w.Scan(t, &project, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES (@domain, 'elsewhere', 'general', 'ready', '{}', '{}', 'pp') RETURNING id`, pgx.NamedArgs{"domain": domain})
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ProjectKind](project).Runtime(),
			[]entity.RuntimeID{entity.NewID[entity.DomainKind](domain).Runtime()})
	}))
	other := e.post("admin", "/v2/recipes", map[string]any{
		"name": "theirs", "kind": "session", "scope": map[string]any{"project_id": project}, "common_settings": common,
		"inputs": []any{}, "configurations": []any{e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{})},
	})
	wantStatus(t, "theirs", other, http.StatusCreated)
	recipeID = other.body["id"].(string)
	r = start("unreadable")
	require.Equal(t, http.StatusForbidden, r.status, "%v", r.body)
	var denied int
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'create_session' AND status = 'denied'`).Scan(&denied))
	require.Equal(t, 1, denied)

	// A refused add of a revision is recorded as one without a recipe is.
	w.Exec(t, `UPDATE resource_groups SET allowed_session_types = '{interactive,batch,inference}' WHERE id = @id`, pgx.NamedArgs{"id": w.Group})
	revision := map[string]any{"image_id": w.Image, "resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}}}
	// The user creates deployments and does not update them.
	seed.NewRole(t, e.pool, seed.Role{
		Scope: entity.NewID[entity.ProjectKind](w.Project).Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate}},
	})
	made := e.post("user", "/v2/deployments", map[string]any{
		"project_id": w.Project, "resource_group_id": w.Group, "name": "theirs", "initial_revision": revision,
	})
	wantStatus(t, "deployment", made, http.StatusCreated)
	id := made.body["id"].(string)
	deploymentRecipe := e.made("deployment", "deployment", map[string]any{"initialRevision": map[string]any{
		"imageId": w.Image, "resourceSlots": []any{e.slot("cpu", "1")},
	}}, []any{}, e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
	using := func(recipeID string) map[string]any {
		return map[string]any{"recipe": map[string]any{"recipe_id": recipeID}}
	}
	for n, body := range []map[string]any{revision, using(deploymentRecipe), using(recipeID)} {
		r = e.post("user", "/v2/deployments/"+id+"/revisions", body)
		require.Equal(t, http.StatusForbidden, r.status, "%v", r.body)
		var count int
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'add_deployment_revision'
			AND entity_type = 'deployment' AND entity_id = $1 AND status = 'denied'`, id).Scan(&count))
		require.Equal(t, n+1, count)
	}
}

// writtenEnv is a server with a deployment recipe whose revision has a port and a health
// check, and a user who creates and updates deployments.
type writtenEnv struct {
	recipeStartEnv
	recipeID string
	graphql  func(query string, variables map[string]any) reply
}

const (
	createMutation = `mutation ($input: CreateDeploymentInput!) { createDeployment(input: $input) { entityId } }`
	addMutation    = `mutation ($id: UUID!, $input: AddDeploymentRevisionInput!) { addDeploymentRevision(deploymentId: $id, input: $input) { fieldId } }`
)

func newWrittenEnv(t *testing.T) writtenEnv {
	t.Helper()
	e := newRecipeStartEnv(t)
	w, post := e.w, e.post
	seed.NewRole(t, e.pool, seed.Role{
		Scope: entity.NewID[entity.ProjectKind](w.Project).Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
		},
	})
	cpu := e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{})
	recipeID := e.made("served", "deployment", map[string]any{"initialRevision": map[string]any{
		"imageId": w.Image, "resourceSlots": []any{e.slot("cpu", "1")},
		"ports":       []any{map[string]any{"port": 8000, "protocol": "HTTP"}},
		"healthCheck": map[string]any{"port": 8000, "path": "/ready", "interval": 5},
	}}, []any{}, cpu)
	graphql := func(query string, variables map[string]any) reply {
		r := post("user", "/admin/gql", map[string]any{"query": query, "variables": variables})
		wantStatus(t, "graphql", r, http.StatusOK)
		return r
	}
	return writtenEnv{recipeStartEnv: e, recipeID: recipeID, graphql: graphql}
}

// A request with a recipe changes what it writes and nothing else, over both APIs alike.
func TestServerReadsARecipeDeploymentRequestAsWritten(t *testing.T) {
	t.Parallel()
	e := newWrittenEnv(t)
	w, post, graphql, recipeID := e.w, e.post, e.graphql, e.recipeID
	type written struct {
		check   string
		changed []string
	}
	entityID := func(r reply, mutation string) string {
		require.Nil(t, r.body["errors"], e.text(r.body))
		node := r.body["data"].(map[string]any)[mutation].(map[string]any)
		if v, ok := node["fieldId"]; ok {
			return v.(string)
		}
		return node["entityId"].(string)
	}
	of := func(revision string) (out written) {
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT concat_ws(' ', health_check_path, health_check_interval, health_check_max_retries), recipe_changed_fields FROM deployment_revisions
			WHERE id = $1 OR id = (SELECT target_revision_id FROM deployments WHERE id = $1)`, revision).Scan(&out.check, &out.changed))
		return out
	}

	check := map[string]any{"port": 8000, "maxRetries": 3}
	got := post("user", "/v2/deployments", map[string]any{
		"project_id": w.Project, "name": "rest", "recipe": map[string]any{"recipe_id": recipeID},
		"initial_revision": map[string]any{"health_check": map[string]any{"port": 8000, "max_retries": 3}},
	})
	wantStatus(t, "rest", got, http.StatusCreated)
	id := got.body["id"].(string)
	want := of(id)
	require.Contains(t, want.check, "/ready")
	require.Equal(t, []string{"initialRevision.healthCheck.maxRetries"}, want.changed)

	// In a variable.
	r := graphql(createMutation, map[string]any{"input": map[string]any{
		"projectId": w.Project, "name": "variable", "recipe": map[string]any{"recipeId": recipeID},
		"initialRevision": map[string]any{"healthCheck": check},
	}})
	require.Equal(t, want, of(entityID(r, "createDeployment")))
	// In the query.
	r = graphql(`mutation ($project: UUID!, $recipe: UUID!) { createDeployment(input: {projectId: $project, name: "literal",
		recipe: {recipeId: $recipe}, initialRevision: {healthCheck: {port: 8000, maxRetries: 3}}}) { entityId } }`,
		map[string]any{"project": w.Project, "recipe": recipeID})
	require.Equal(t, want, of(entityID(r, "createDeployment")))

	r = graphql(addMutation,
		map[string]any{"id": id, "input": map[string]any{"recipe": map[string]any{"recipeId": recipeID}, "healthCheck": check}})
	require.Equal(t, want, of(entityID(r, "addDeploymentRevision")))

	// Without a recipe the schema defaults stay.
	r = graphql(createMutation, map[string]any{"input": map[string]any{
		"projectId": w.Project, "resourceGroupId": w.Group, "name": "plain",
		"initialRevision": map[string]any{"imageId": w.Image, "ports": []any{map[string]any{"port": 8000, "protocol": "HTTP"}},
			"resourceSlots": []any{map[string]any{"slotName": "cpu", "quantity": "1"}}, "healthCheck": map[string]any{"port": 8000}},
	}})
	plain := of(entityID(r, "createDeployment"))
	require.Contains(t, plain.check, "/health")
}

// A zero resource group of a create is not one left out.
func TestServerRefusesAZeroResourceGroupOfARecipeDeployment(t *testing.T) {
	t.Parallel()
	e := newWrittenEnv(t)
	w, post, graphql, recipeID := e.w, e.post, e.graphql, e.recipeID
	got := post("user", "/v2/deployments", map[string]any{
		"project_id": w.Project, "name": "zero", "resource_group_id": uuid.Nil, "recipe": map[string]any{"recipe_id": recipeID},
	})
	require.Equal(t, http.StatusBadRequest, got.status, "%v", got.body)
	require.Contains(t, e.text(got.body), "resource_group_id is not a resource group")
	r := graphql(createMutation, map[string]any{"input": map[string]any{
		"projectId": w.Project, "name": "zero", "resourceGroupId": uuid.Nil, "recipe": map[string]any{"recipeId": recipeID},
	}})
	require.Contains(t, e.text(r.body), "resourceGroupId is not a resource group")
}

// The input errors of a recipe request are those of the deployment and of the operation.
func TestServerTellsTheOperationOfAWrongRecipeDeploymentRequest(t *testing.T) {
	t.Parallel()
	e := newWrittenEnv(t)
	w, post, graphql, recipeID := e.w, e.post, e.graphql, e.recipeID
	made := post("user", "/v2/deployments", map[string]any{"project_id": w.Project, "name": "base", "recipe": map[string]any{"recipe_id": recipeID}})
	wantStatus(t, "base", made, http.StatusCreated)
	id := made.body["id"].(string)
	broken := map[string]any{"recipeId": recipeID, "inputs": 5}
	r := graphql(createMutation, map[string]any{"input": map[string]any{"projectId": w.Project, "name": "broken", "recipe": broken}})
	require.Contains(t, e.text(r.body), "deployment_create_bad-request")
	r = graphql(addMutation, map[string]any{"id": id, "input": map[string]any{"recipe": broken}})
	require.Contains(t, e.text(r.body), "deployment_update_bad-request")
	got := post("user", "/v2/deployments/"+id+"/revisions", map[string]any{"recipe": map[string]any{
		"recipe_id": recipeID, "configuration_id": e.configurationID(recipeID, "cpu"), "inputs": map[string]any{"nope": 1},
	}})
	require.Equal(t, http.StatusBadRequest, got.status, "%v", got.body)
	require.Contains(t, e.text(got.body), "recipe_update_bad-request")
}
