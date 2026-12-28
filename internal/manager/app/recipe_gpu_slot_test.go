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
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A deployment revision stores its slots as written, so a recipe of a deployment or a model
// deployment takes cuda.mem and not cuda.shares or cuda.device, which only a session create
// converts.
func TestServerRefusesTheGPUInputsOfASessionInADeploymentRecipe(t *testing.T) {
	e := newRecipeStartEnv(t)
	w, post, made, configuration, slot := e.w, e.post, e.made, e.configuration, e.slot
	project := entity.NewID[entity.ProjectKind](w.Project)
	model := modeldeployment.Kind{}.Type()
	seed.NewRole(t, e.pool, seed.Role{
		Scope: project.Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
			{On: model, Perm: rbac.PermissionCreate}, {On: model, Perm: rbac.PermissionUpdate},
			{On: model, Perm: rbac.PermissionRead}, {On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
		},
	})
	var variant, folder uuid.UUID
	w.Scan(t, &variant, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', @d) RETURNING id`, pgx.NamedArgs{
		"d": `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`,
	})
	w.Scan(t, &folder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('weights', @p, '/mnt/weights', 'project:x', 'model', false, 'ro', 'ready') RETURNING id`, pgx.NamedArgs{"p": w.Project})
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.VFolderKind](folder).Runtime(),
			[]entity.RuntimeID{project.Runtime()})
	}))
	cpu := map[string]any{"type": "cpu"}
	named := map[string]any{"type": "named", "device_model_ids": []any{e.model}}
	const reason = "write the GPU as cuda.mem"
	gql := func(token, query string, variables map[string]any) reply {
		return post(token, "/admin/gql", map[string]any{"query": query, "variables": variables})
	}
	gqlConfiguration := func(condition string, settings map[string]any) map[string]any {
		out := map[string]any{"name": "a", "settings": settings, "deviceCondition": map[string]any{"type": condition}}
		if condition == "NAMED" {
			out["deviceCondition"] = map[string]any{"type": condition, "deviceModelIds": []any{e.model}}
		}
		return out
	}
	refusedREST := func(name, path string, body map[string]any) {
		r := post("user", path, body)
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", name, r.body)
		require.Contains(t, e.text(r.body), reason, name)
	}
	refusedGQL := func(name, query string, variables map[string]any) {
		r := gql("user", query, variables)
		wantStatus(t, name, r, http.StatusOK)
		require.Contains(t, e.text(r.body["errors"]), reason, name)
		require.Contains(t, e.text(r.body["errors"]), "bad-request", name)
	}

	made("session", "session", map[string]any{"imageId": w.Image, "resources": []any{slot("cuda.device", "1")}}, []any{},
		configuration("h100", named, map[string]any{}))
	made("session-shares", "session", map[string]any{"imageId": w.Image, "resources": []any{slot("cuda.shares", "1")}}, []any{},
		configuration("h100", named, map[string]any{}))

	for _, kind := range []struct {
		name, gqlKind, path string
		createDeployment    string
		addRevision         string
		inputs              []any
		revision            map[string]any
	}{
		{
			name: "deployment", gqlKind: "DEPLOYMENT", path: "/v2/deployments",
			createDeployment: `mutation ($input: CreateDeploymentInput!) { createDeployment(input: $input) { entityId } }`,
			addRevision:      `mutation ($id: UUID!, $input: AddDeploymentRevisionInput!) { addDeploymentRevision(deploymentId: $id, input: $input) { fieldId } }`,
			inputs:           []any{}, revision: map[string]any{},
		},
		{
			name: "model_deployment", gqlKind: "MODEL_DEPLOYMENT", path: "/v2/model-deployments",
			createDeployment: `mutation ($input: CreateModelDeploymentInput!) { createModelDeployment(input: $input) { entityId } }`,
			addRevision:      `mutation ($id: UUID!, $input: AddModelRevisionInput!) { addModelRevision(modelDeploymentId: $id, input: $input) { fieldId } }`,
			inputs: []any{map[string]any{
				"name": "model", "type": "vfolder", "default_vfolder_id": folder, "target": map[string]any{"mount_destination": "/models"},
			}},
			revision: map[string]any{"runtimeVariantId": variant},
		},
	} {
		t.Run(kind.name, func(t *testing.T) {
			settings := func(slots ...any) map[string]any {
				revision := map[string]any{"imageId": w.Image, "resourceSlots": append([]any{slot("cpu", "1")}, slots...)}
				for k, v := range kind.revision {
					revision[k] = v
				}
				return map[string]any{"initialRevision": revision}
			}
			override := func(slots ...any) map[string]any {
				return map[string]any{"initialRevision": map[string]any{"resourceSlots": append([]any{slot("cpu", "1")}, slots...)}}
			}
			mem := slot("cuda.mem", "1073741824")
			good := made(kind.name+"-good", kind.name, settings(mem), kind.inputs,
				configuration("gpu", named, map[string]any{}), configuration("cpu", cpu, override()))
			single := made(kind.name+"-single", kind.name, settings(mem), kind.inputs, configuration("gpu", named, map[string]any{}))

			// A create and a new revision of a recipe refuse both slots, in the common settings and
			// in a configuration, of any quantity, over both APIs.
			for _, tc := range []struct {
				name          string
				common        map[string]any
				condition     map[string]any
				gqlCondition  string
				configuration map[string]any
			}{
				{"device", settings(slot("cuda.device", "1")), named, "NAMED", map[string]any{}},
				{"shares", settings(slot("cuda.shares", "1")), named, "NAMED", map[string]any{}},
				{"configuration", settings(mem), named, "NAMED", override(slot("cuda.shares", "1"))},
				{"zero", settings(slot("cuda.device", "0")), cpu, "CPU", map[string]any{}},
				{"zero-configuration", settings(), cpu, "CPU", override(slot("cuda.shares", "0"))},
			} {
				revision := map[string]any{
					"common_settings": tc.common, "inputs": kind.inputs,
					"configurations": []any{configuration("a", tc.condition, tc.configuration)},
				}
				create := map[string]any{"name": kind.name + tc.name, "kind": kind.name, "scope": map[string]any{"project_id": w.Project}}
				for k, v := range revision {
					create[k] = v
				}
				r := post("admin", "/v2/recipes", create)
				require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", tc.name, r.body)
				require.Contains(t, e.text(r.body), reason, tc.name)
				r = post("admin", "/v2/recipes/"+good+"/revisions", revision)
				require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", tc.name, r.body)
				require.Contains(t, e.text(r.body), reason, tc.name)

				input := map[string]any{"commonSettings": tc.common, "configurations": []any{gqlConfiguration(tc.gqlCondition, tc.configuration)}}
				r = gql("admin", `mutation ($input: CreateRecipeInput!) { createRecipe(input: $input) { entityId } }`,
					map[string]any{"input": map[string]any{
						"name": kind.name + tc.name, "kind": kind.gqlKind, "scope": map[string]any{"projectId": w.Project},
						"commonSettings": tc.common, "configurations": input["configurations"],
					}})
				require.Contains(t, e.text(r.body["errors"]), reason, tc.name)
				r = gql("admin", `mutation ($id: UUID!, $input: AddRecipeRevisionInput!) { addRecipeRevision(id: $id, input: $input) { fieldId } }`,
					map[string]any{"id": good, "input": input})
				require.Contains(t, e.text(r.body["errors"]), reason, tc.name)
			}

			suggest := func(recipeID string) []any {
				r := post("user", "/v2/recipes/suggestions", map[string]any{"recipe_id": recipeID, "project_id": w.Project})
				wantStatus(t, "suggestions", r, http.StatusOK)
				return r.body["suggestions"].([]any)
			}
			start := func(name, recipeID string) string {
				r := post("user", kind.path, map[string]any{"project_id": w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipeID}})
				wantStatus(t, name, r, http.StatusCreated)
				return r.body["id"].(string)
			}
			// The first suggestion that starts now is the one a start with a name alone makes.
			first := suggest(good)[0].(map[string]any)
			require.Equal(t, true, first["starts_now"])
			require.Equal(t, e.configurationID(good, "gpu"), first["configuration_id"])
			deploymentID := start("started", good)
			var chosen uuid.UUID
			table, owner := "deployment_revisions", "deployment_id"
			if kind.name == "model_deployment" {
				table, owner = "model_revisions", "model_deployment_id"
			}
			require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT recipe_configuration_id FROM `+table+` WHERE `+owner+` = $1`,
				deploymentID).Scan(&chosen))
			require.Equal(t, first["configuration_id"], chosen.String())

			// A request that writes either slot over the recipe is refused: no other configuration
			// starts instead.
			using := func(recipeID string) map[string]any { return map[string]any{"recipe_id": recipeID} }
			restSlots := []any{map[string]any{"slot_name": "cuda.device", "quantity": "1"}}
			gqlSlots := []any{map[string]any{"slotName": "cuda.shares", "quantity": "0"}}
			revisions := kind.path + "/" + deploymentID + "/revisions"
			overridden := func(recipeID string) {
				refusedREST("create", kind.path, map[string]any{
					"project_id": w.Project, "name": "overridden", "recipe": using(recipeID),
					"initial_revision": map[string]any{"resource_slots": restSlots},
				})
				refusedREST("add", revisions, map[string]any{"recipe": using(recipeID), "resource_slots": restSlots})
				refusedGQL("create graphql", kind.createDeployment, map[string]any{"input": map[string]any{
					"projectId": w.Project, "name": "overridden", "recipe": map[string]any{"recipeId": recipeID},
					"initialRevision": map[string]any{"resourceSlots": gqlSlots},
				}})
				refusedGQL("add graphql", kind.addRevision, map[string]any{"id": deploymentID, "input": map[string]any{
					"recipe": map[string]any{"recipeId": recipeID}, "resourceSlots": gqlSlots,
				}})
			}
			overridden(good)

			// A recipe saved with such a slot reads, renames and is left out of the suggestions;
			// a start from it is refused and a new revision repairs it.
			for _, stored := range []string{"cuda.device", "cuda.shares"} {
				w.Exec(t, `UPDATE recipe_revisions SET common_settings =
						replace(replace(common_settings::text, 'cuda.mem', @slot), '"1073741824"', '"1"')::jsonb
					WHERE recipe_id = @id AND id = (SELECT current_revision_id FROM recipes WHERE id = @id)`,
					pgx.NamedArgs{"slot": stored, "id": single})
				read := as(t, "user").do(http.MethodGet, e.base+app.APIPrefix+"/v2/recipes/"+single, "")
				wantStatus(t, "read "+stored, read, http.StatusOK)
				renamed := gql("admin", `mutation ($id: UUID!, $input: UpdateRecipeInput!) { updateRecipe(id: $id, input: $input) { name } }`,
					map[string]any{"id": single, "input": map[string]any{"name": kind.name + "-renamed-" + stored}})
				require.Nil(t, renamed.body["errors"], e.text(renamed.body))
				require.Empty(t, suggest(single))
				refusedREST("name only "+stored, kind.path, map[string]any{"project_id": w.Project, "name": "stored", "recipe": using(single)})
				refusedREST("configuration "+stored, kind.path, map[string]any{
					"project_id": w.Project, "name": "stored",
					"recipe": map[string]any{"recipe_id": single, "configuration_id": e.configurationID(single, "gpu")},
				})
				refusedREST("add "+stored, revisions, map[string]any{"recipe": using(single)})

				r := post("admin", "/v2/recipes/"+single+"/revisions", map[string]any{
					"common_settings": settings(mem), "inputs": kind.inputs,
					"configurations": []any{configuration("gpu", named, map[string]any{})},
				})
				wantStatus(t, "repair "+stored, r, http.StatusCreated)
				require.NotEmpty(t, suggest(single))
			}
			start("repaired", single)
			r := as(t, "admin").do(http.MethodPost, e.base+app.APIPrefix+"/v2/recipes/"+single+"/delete", "")
			wantStatus(t, "delete", r, http.StatusOK)
		})
	}
}
