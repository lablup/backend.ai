package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A model deployment starts from a recipe over both APIs with the first suggestion, a revision
// added from one stays in the group of the deployment and leaves the deployment, and what the
// caller cannot use is refused without its id.
func TestServerStartsAModelDeploymentFromARecipe(t *testing.T) {
	e := newRecipeStartEnv(t)
	pool, w, post, made, configuration, slot, text := e.pool, e.w, e.post, e.made, e.configuration, e.slot, e.text
	project := entity.NewID[entity.ProjectKind](w.Project)
	provision := func(id entity.RuntimeID) {
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{project.Runtime()})
		}))
	}
	model := modeldeployment.Kind{}.Type()
	var user uuid.UUID
	w.Scan(t, &user, `SELECT id FROM users WHERE id = @id`, pgx.NamedArgs{"id": w.User})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](user)}, Grants: []seed.Grant{
		{On: model, Perm: rbac.PermissionCreate}, {On: model, Perm: rbac.PermissionRead},
		{On: model, Perm: rbac.PermissionUpdate}, {On: model, Perm: rbac.PermissionSoftDelete},
		{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	var variant, folder uuid.UUID
	w.Scan(t, &variant, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', @d) RETURNING id`, pgx.NamedArgs{
		"d": `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`,
	})
	w.Scan(t, &folder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('weights', @p, '/mnt/weights', 'project:x', 'model', false, 'ro', 'ready') RETURNING id`, pgx.NamedArgs{"p": w.Project})
	provision(entity.NewID[entity.VFolderKind](folder).Runtime())

	common := map[string]any{
		"replicaCount": 2, "tags": []any{"recipe"},
		"initialRevision": map[string]any{"imageId": w.Image, "runtimeVariantId": variant, "resourceSlots": []any{slot("cpu", "1")}},
	}
	inputs := []any{map[string]any{"name": "model", "type": "vfolder", "required": true, "target": map[string]any{"mount_destination": "/models"}}}
	cpu := map[string]any{"type": "cpu"}
	plain := made("plain", "model_deployment", common, inputs,
		configuration("first", cpu, map[string]any{}), configuration("second", cpu, map[string]any{}))
	var revision uuid.UUID
	w.Scan(t, &revision, `SELECT current_revision_id FROM recipes WHERE id = @id`, pgx.NamedArgs{"id": plain})
	using := func(recipeID string) map[string]any {
		return map[string]any{"recipe_id": recipeID, "inputs": map[string]any{"model": folder}}
	}

	// What a model revision and its deployment keep.
	type stored struct {
		revision, configuration, tags string
		replicas                      int32
		changed                       []string
	}
	of := func(modelID any, number int) stored {
		var out stored
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT coalesce(r.recipe_revision_id::text, ''),
			coalesce(r.recipe_configuration_id::text, ''), array_to_string(d.tags, ','), d.replica_count, r.recipe_changed_fields
			FROM model_revisions r JOIN deployments d ON d.id = r.model_deployment_id
			WHERE r.model_deployment_id = $1 AND r.revision_number = $2`, modelID, number).
			Scan(&out.revision, &out.configuration, &out.tags, &out.replicas, &out.changed))
		return out
	}

	// A project, a recipe and a name make the model deployment of the first suggestion, over REST.
	got := post("user", "/v2/model-deployments", map[string]any{"project_id": w.Project, "name": "rest", "recipe": using(plain)})
	wantStatus(t, "rest", got, http.StatusCreated)
	rest := got.body["id"].(string)
	require.Equal(t, stored{
		revision: revision.String(), configuration: e.configurationID(plain, "first"), tags: "recipe", replicas: 2,
		changed: []string{"inputs.model"},
	}, of(rest, 1))
	got = post("user", "/v2/model-deployments/"+rest+"/revisions/search", map[string]any{})
	wantStatus(t, "revisions", got, http.StatusOK)
	first := got.body["items"].([]any)[0].(map[string]any)
	require.Equal(t, plain, first["recipe_id"])
	require.Equal(t, e.configurationID(plain, "first"), first["recipe_configuration_id"])
	require.Equal(t, []any{"inputs.model"}, first["recipe_changed_fields"])

	gql := func(query string, variables map[string]any) map[string]any {
		r := post("user", "/admin/gql", map[string]any{"query": query, "variables": variables})
		wantStatus(t, "graphql", r, http.StatusOK)
		require.Nil(t, r.body["errors"], text(r.body))
		return r.body["data"].(map[string]any)
	}
	const revisionFields = `recipe { entityId } recipeRevision { fieldId } recipeConfiguration { fieldId } recipeChangedFields`
	graphqlRecipe := map[string]any{"recipeId": plain, "configurationId": e.configurationID(plain, "second"), "inputs": map[string]any{"model": folder}}
	node := gql(`mutation ($input: CreateModelDeploymentInput!) { createModelDeployment(input: $input) {
			entityId revisions { items { `+revisionFields+` } } } }`,
		map[string]any{"input": map[string]any{"projectId": w.Project, "name": "graphql", "replicaCount": 1, "recipe": graphqlRecipe}},
	)["createModelDeployment"].(map[string]any)
	id := node["entityId"].(string)
	kept := node["revisions"].(map[string]any)["items"].([]any)[0].(map[string]any)
	require.Equal(t, plain, kept["recipe"].(map[string]any)["entityId"])
	require.Equal(t, revision.String(), kept["recipeRevision"].(map[string]any)["fieldId"])
	require.Equal(t, e.configurationID(plain, "second"), kept["recipeConfiguration"].(map[string]any)["fieldId"])
	require.Equal(t, []any{"replicaCount", "inputs.model"}, kept["recipeChangedFields"])

	// A revision added from a recipe takes no value of the deployment, over both APIs.
	got = post("user", "/v2/model-deployments/"+id+"/revisions", map[string]any{"recipe": using(plain)})
	wantStatus(t, "add", got, http.StatusCreated)
	require.Equal(t, e.configurationID(plain, "first"), got.body["recipe_configuration_id"])
	added := gql(`mutation ($id: UUID!, $input: AddModelRevisionInput!) { addModelRevision(modelDeploymentId: $id, input: $input) { `+
		revisionFields+` } }`, map[string]any{"id": id, "input": map[string]any{"recipe": graphqlRecipe}},
	)["addModelRevision"].(map[string]any)
	require.Equal(t, e.configurationID(plain, "second"), added["recipeConfiguration"].(map[string]any)["fieldId"])
	require.Equal(t, stored{
		revision: revision.String(), configuration: e.configurationID(plain, "second"), tags: "recipe", replicas: 1,
		changed: []string{"inputs.model"},
	}, of(id, 3))

	// A revision takes a combination of the resource group of its deployment only.
	gpu := made("gpu", "model_deployment", map[string]any{"initialRevision": map[string]any{
		"imageId": w.Image, "runtimeVariantId": variant, "resourceSlots": []any{slot("cpu", "1"), slot("cuda.mem", "1073741824")},
	}}, inputs, configuration("h100", map[string]any{"type": "named", "device_model_ids": []any{e.model}}, map[string]any{}))
	cpuGroup := w.NewGroup(t, true)
	provision(entity.NewID[entity.ResourceGroupKind](cpuGroup).Runtime())
	agent := w.Agent(t, cpuGroup, "x86_64", map[uuid.UUID]string{w.CPU: "64"})
	w.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@a, @mem, 549755813888)`,
		pgx.NamedArgs{"a": agent, "mem": w.Mem})
	got = post("user", "/v2/model-deployments", map[string]any{
		"project_id": w.Project, "name": "cpu-only", "resource_group_id": cpuGroup, "recipe": using(plain),
	})
	wantStatus(t, "cpu group", got, http.StatusCreated)
	cpuOnly := got.body["id"].(string)

	refused := func(name, path string, status int, body map[string]any, contains string) {
		r := post("user", path, body)
		require.Equal(t, status, r.status, "%s: %v", name, r.body)
		require.Contains(t, text(r.body), contains, name)
		for _, secret := range []string{e.folder.String(), "secret-folder", e.hidden.String()} {
			require.NotContains(t, text(r.body), secret, name)
		}
	}
	create := func(name string, status int, body map[string]any, contains string) {
		body["project_id"], body["name"] = w.Project, name
		refused(name, "/v2/model-deployments", status, body, contains)
	}
	add := func(name, deploymentID string, status int, body map[string]any, contains string) {
		refused(name, "/v2/model-deployments/"+deploymentID+"/revisions", status, body, contains)
	}
	add("other group", cpuOnly, http.StatusBadRequest, map[string]any{"recipe": using(gpu)}, "no combination")
	got = post("user", "/v2/model-deployments", map[string]any{"project_id": w.Project, "name": "gpu", "recipe": using(gpu)})
	wantStatus(t, "gpu", got, http.StatusCreated)

	create("too large", http.StatusBadRequest, map[string]any{
		"recipe": using(plain), "initial_revision": map[string]any{"resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1000"}}},
	}, "over-node")
	create("preset", http.StatusBadRequest, map[string]any{
		"recipe": using(plain), "initial_revision": map[string]any{"revision_preset_id": uuid.Must(uuid.NewV7())},
	}, "revision preset")
	add("add preset", id, http.StatusBadRequest, map[string]any{"recipe": using(plain), "revision_preset_id": uuid.Must(uuid.NewV7())}, "revision preset")
	session := made("session", "session", map[string]any{}, []any{}, configuration("cpu", cpu, map[string]any{}))
	create("kind", http.StatusBadRequest, map[string]any{"recipe": map[string]any{"recipe_id": session}}, "kind")
	add("add kind", id, http.StatusBadRequest, map[string]any{"recipe": map[string]any{"recipe_id": session}}, "kind")
	hiddenFolder := map[string]any{"recipe_id": plain, "inputs": map[string]any{"model": e.folder}}
	create("folder", http.StatusForbidden, map[string]any{"recipe": hiddenFolder}, "")
	add("add folder", id, http.StatusForbidden, map[string]any{"recipe": hiddenFolder}, "")
	// A zero id is not one left out: no group is chosen for it, and no folder comes from the inputs.
	create("zero group", http.StatusBadRequest, map[string]any{"recipe": using(plain), "resource_group_id": uuid.Nil}, "resource_group_id")
	zeroMount := map[string]any{"vfolder_id": uuid.Nil}
	create("zero folder", http.StatusBadRequest, map[string]any{
		"recipe": using(plain), "initial_revision": map[string]any{"model_mount_config": zeroMount},
	}, "")
	add("add zero folder", id, http.StatusBadRequest, map[string]any{"recipe": using(plain), "model_mount_config": zeroMount}, "")
	refusedGQL := func(name, query string, variables map[string]any) {
		r := post("user", "/admin/gql", map[string]any{"query": query, "variables": variables})
		wantStatus(t, name, r, http.StatusOK)
		require.NotNil(t, r.body["errors"], "%s: %v", name, r.body)
	}
	createGQL := `mutation ($input: CreateModelDeploymentInput!) { createModelDeployment(input: $input) { entityId } }`
	refusedGQL("zero group", createGQL, map[string]any{"input": map[string]any{
		"projectId": w.Project, "name": "zero-gql", "resourceGroupId": uuid.Nil, "recipe": graphqlRecipe,
	}})
	zeroMountGQL := map[string]any{"vfolderId": uuid.Nil}
	refusedGQL("zero folder", createGQL, map[string]any{"input": map[string]any{
		"projectId": w.Project, "name": "zero-gql", "recipe": graphqlRecipe,
		"initialRevision": map[string]any{"modelMountConfig": zeroMountGQL},
	}})
	refusedGQL("add zero folder", `mutation ($id: UUID!, $input: AddModelRevisionInput!) { addModelRevision(modelDeploymentId: $id, input: $input) { fieldId } }`,
		map[string]any{"id": id, "input": map[string]any{"recipe": graphqlRecipe, "modelMountConfig": zeroMountGQL}})

	// Without a recipe the resource group and the first revision are needed as before.
	create("bare", http.StatusBadRequest, map[string]any{}, "")

	// A recipe with no first revision starts when the request writes what it misses.
	empty := made("no-revision", "model_deployment", map[string]any{}, inputs, configuration("cpu", cpu, map[string]any{}))
	create("missing", http.StatusBadRequest, map[string]any{"recipe": using(empty)}, "no combination")
	got = post("user", "/v2/model-deployments", map[string]any{
		"project_id": w.Project, "name": "written", "recipe": using(empty), "initial_revision": map[string]any{
			"image_id": w.Image, "runtime_variant_id": variant, "resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}},
		},
	})
	wantStatus(t, "written", got, http.StatusCreated)

	terminated := post("user", "/v2/model-deployments/"+cpuOnly+"/terminate", map[string]any{})
	wantStatus(t, "terminate", terminated, http.StatusAccepted)
	add("terminated", cpuOnly, http.StatusConflict, map[string]any{"recipe": using(plain)}, "")

	w.Exec(t, `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = @id`, pgx.NamedArgs{"id": plain})
	create("deleted", http.StatusConflict, map[string]any{"recipe": using(plain)}, "deleted")
	add("add deleted", id, http.StatusConflict, map[string]any{"recipe": using(plain)}, "deleted")
}
