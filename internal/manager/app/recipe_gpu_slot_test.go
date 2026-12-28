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

// A recipe of a deployment or a model deployment takes the GPU as a session recipe does: what is
// suggested starts, and the revision holds the converted input.
func TestServerStartsADeploymentRecipeWithTheGPUInputsOfASession(t *testing.T) {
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
	// The memory of one cuda.shares of the group.
	const share = int64(1) << 30
	w.Exec(t, `WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options, cuda_share_unit_memory)
			VALUES ('shares', 'fifo', '{}', @unit) RETURNING id)
		UPDATE resource_groups SET scheduling_profile_id = (SELECT id FROM p) WHERE id = @group`,
		pgx.NamedArgs{"unit": share, "group": w.Group})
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
	named := map[string]any{"type": "named", "device_model_ids": []any{e.model}}

	for _, kind := range []struct {
		name, path, addRevision, table, owner string
		inputs                                []any
		revision                              map[string]any
	}{
		{
			name: "deployment", path: "/v2/deployments", table: "deployment_revision", owner: "deployment_id",
			addRevision: `mutation ($id: UUID!, $input: AddDeploymentRevisionInput!) { addDeploymentRevision(deploymentId: $id, input: $input) { fieldId } }`,
			inputs:      []any{}, revision: map[string]any{},
		},
		{
			name: "model_deployment", path: "/v2/model-deployments", table: "model_revision", owner: "model_deployment_id",
			addRevision: `mutation ($id: UUID!, $input: AddModelRevisionInput!) { addModelRevision(modelDeploymentId: $id, input: $input) { fieldId } }`,
			inputs: []any{map[string]any{
				"name": "model", "type": "vfolder", "default_vfolder_id": folder, "target": map[string]any{"mount_destination": "/models"},
			}},
			revision: map[string]any{"runtimeVariantId": variant},
		},
	} {
		t.Run(kind.name, func(t *testing.T) {
			revisionOf := func(slots ...any) map[string]any {
				revision := map[string]any{"imageId": w.Image, "resourceSlots": slots}
				for k, v := range kind.revision {
					revision[k] = v
				}
				return map[string]any{"initialRevision": revision}
			}
			settings := func(slots ...any) map[string]any {
				return revisionOf(append([]any{slot("cpu", "1")}, slots...)...)
			}
			recipeOf := func(name string, slots ...any) string {
				return made(kind.name+"-"+name, kind.name, settings(slots...), kind.inputs,
					configuration("gpu", named, map[string]any{}))
			}
			suggest := func(body map[string]any) []any {
				r := post("user", "/v2/recipes/suggestions", body)
				wantStatus(t, "suggestions", r, http.StatusOK)
				return r.body["suggestions"].([]any)
			}
			startsNow := func(body map[string]any) {
				got := suggest(body)
				require.NotEmpty(t, got)
				require.Equal(t, true, got[0].(map[string]any)["starts_now"])
			}
			// The GPU of the latest revision of the workload.
			holds := func(id string, devices int32, memory int64) {
				var gotDevices int32
				var gotMemory int64
				require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT r.cuda_devices, s.quantity::bigint
					FROM `+kind.table+`s r JOIN `+kind.table+`_resource_slots s ON s.`+kind.table+`_id = r.id
						JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
					WHERE r.`+kind.owner+` = $1 AND t.slot_name = 'cuda.mem'
					ORDER BY r.revision_number DESC LIMIT 1`, id).Scan(&gotDevices, &gotMemory))
				require.Equal(t, devices, gotDevices)
				require.Equal(t, memory, gotMemory)
			}
			start := func(name, recipeID string) string {
				startsNow(map[string]any{"recipe_id": recipeID, "project_id": w.Project})
				r := post("user", kind.path, map[string]any{"project_id": w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipeID}})
				wantStatus(t, name, r, http.StatusCreated)
				return r.body["id"].(string)
			}

			devices := recipeOf("device", slot("cuda.device", "1"))
			shares := recipeOf("shares", slot("cuda.shares", "3"))
			byDevice := start("device", devices)
			holds(byDevice, 1, 0)
			holds(start("shares", shares), 0, 3*share)
			// The agent of the group has two devices.
			require.Empty(t, suggest(map[string]any{"recipe_id": recipeOf("three", slot("cuda.device", "3")), "project_id": w.Project}))

			// An added revision starts from what is suggested for the deployment.
			revisions := kind.path + "/" + byDevice + "/revisions"
			startsNow(map[string]any{"recipe_id": shares, "deployment_id": byDevice})
			r := post("user", revisions, map[string]any{"recipe": map[string]any{"recipe_id": shares}})
			wantStatus(t, "add", r, http.StatusCreated)
			holds(byDevice, 0, 3*share)

			// What the request writes replaces the slots of the recipe, in another unit too.
			r = post("user", revisions, map[string]any{
				"recipe":         map[string]any{"recipe_id": devices},
				"resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}, map[string]any{"slot_name": "cuda.shares", "quantity": "2"}},
			})
			wantStatus(t, "overridden", r, http.StatusCreated)
			holds(byDevice, 0, 2*share)
			r = post("user", "/admin/gql", map[string]any{"query": kind.addRevision, "variables": map[string]any{
				"id": byDevice, "input": map[string]any{
					"recipe": map[string]any{"recipeId": shares}, "resourceSlots": []any{slot("cpu", "1"), slot("cuda.device", "2")},
				},
			}})
			require.Nil(t, r.body["errors"], e.text(r.body))
			holds(byDevice, 2, 0)

			// Two units of the GPU are not taken together.
			const reason = "cannot be combined in one request"
			r = post("admin", "/v2/recipes", map[string]any{
				"name": kind.name + "-both", "kind": kind.name, "scope": map[string]any{"project_id": w.Project},
				"common_settings": settings(slot("cuda.device", "1"), slot("cuda.shares", "1")), "inputs": kind.inputs,
				"configurations": []any{configuration("gpu", named, map[string]any{})},
			})
			require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
			require.Contains(t, e.text(r.body), reason)
			r = post("user", revisions, map[string]any{
				"recipe":         map[string]any{"recipe_id": devices},
				"resource_slots": []any{map[string]any{"slot_name": "cuda.device", "quantity": "1"}, map[string]any{"slot_name": "cuda.mem", "quantity": "1"}},
			})
			require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
			require.Contains(t, e.text(r.body), reason)

			// A revision keeps cuda.mem 0 for slots that are a GPU of 0 only, so it needs the slot type.
			cpu := map[string]any{"type": "cpu"}
			enable := func(enabled bool) {
				w.Exec(t, `UPDATE resource_slot_types SET enabled = @enabled WHERE slot_name = 'cuda.mem'`,
					pgx.NamedArgs{"enabled": enabled})
			}
			for _, zero := range []string{"cuda.mem", "cuda.device"} {
				id := made(kind.name+"-zero-"+zero, kind.name, revisionOf(slot(zero, "0")), kind.inputs,
					configuration("cpu", cpu, map[string]any{}))
				holds(start("zero-"+zero, id), 0, 0)
				beside := made(kind.name+"-beside-"+zero, kind.name, settings(slot(zero, "0")), kind.inputs,
					configuration("cpu", cpu, map[string]any{}))
				enable(false)
				// Beside another slot the revision keeps nothing of the GPU of 0.
				start("beside-"+zero, beside)
				require.Empty(t, suggest(map[string]any{"recipe_id": id, "project_id": w.Project}), zero)
				enable(true)
			}
		})
	}
}
