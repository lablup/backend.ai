package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A recipe the create of its values would reject is saved, is not suggested, and starts when
// the request writes what is missing. A default folder in the trash is an input to choose.
func TestServerSuggestsNoRecipeTheCreateRejects(t *testing.T) {
	e := newRecipeStartEnv(t)
	w, post, made, configuration, slot := e.w, e.post, e.made, e.configuration, e.slot
	project := entity.NewID[entity.ProjectKind](w.Project)
	model := modeldeployment.Kind{}.Type()
	seed.NewRole(t, e.pool, seed.Role{
		Scope: project.Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
			{On: model, Perm: rbac.PermissionCreate}, {On: model, Perm: rbac.PermissionRead},
			{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
		},
	})
	variant := func(name string) (id uuid.UUID) {
		w.Scan(t, &id, `INSERT INTO runtime_variants (name, default_model_definition) VALUES (@n, @d) RETURNING id`, pgx.NamedArgs{
			"n": name, "d": `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`,
		})
		return id
	}
	rv, other := variant("rv"), variant("other")
	var preset uuid.UUID
	w.Scan(t, &preset, `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES (@v, 'p', 1, 'env', 'str', 'P') RETURNING id`, pgx.NamedArgs{"v": other})
	folder := func(name string) (id uuid.UUID) {
		w.Scan(t, &id, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			VALUES (@n::text, @p, '/mnt/' || @n::text, 'project:x', 'model', false, 'ro', 'ready') RETURNING id`, pgx.NamedArgs{"n": name, "p": w.Project})
		require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
			return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.VFolderKind](id).Runtime(),
				[]entity.RuntimeID{project.Runtime()})
		}))
		return id
	}
	weights, spare := folder("weights"), folder("spare")
	cpu := map[string]any{"type": "cpu"}
	recipeOf := func(name, kind string, common map[string]any, inputs []any) string {
		return made(name, kind, common, inputs, configuration("cpu", cpu, map[string]any{}))
	}
	revision := func(extra map[string]any) map[string]any {
		out := map[string]any{"imageId": w.Image, "resourceSlots": []any{slot("cpu", "1")}}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	suggest := func(recipeID string) []any {
		r := post("user", "/v2/recipes/suggestions", map[string]any{"recipe_id": recipeID, "project_id": w.Project})
		wantStatus(t, "suggestions", r, http.StatusOK)
		return r.body["suggestions"].([]any)
	}
	start := func(path, name, recipeID string, more map[string]any) reply {
		body := map[string]any{"project_id": w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipeID}}
		for k, v := range more {
			body[k] = v
		}
		return post("user", path, body)
	}
	const deployments, models = "/v2/deployments", "/v2/model-deployments"
	// left checks that a start with a name alone is rejected, that nothing is suggested, and
	// that the request that writes the values starts.
	left := func(name, path, recipeID string, fix map[string]any) {
		t.Helper()
		r := start(path, name, recipeID, nil)
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", name, r.body)
		assert.Empty(t, suggest(recipeID), name)
		wantStatus(t, name+" written", start(path, name+"-written", recipeID, fix), http.StatusCreated)
	}
	http8000 := []any{map[string]any{"port": 8000, "protocol": "http"}}
	written := map[string]any{"initial_revision": map[string]any{"ports": http8000}}

	for name, extra := range map[string]map[string]any{
		"health":      {"healthCheck": map[string]any{"port": 8000}},
		"health-path": {"healthCheck": map[string]any{"path": "/health"}},
		"metrics":     {"metricsEndpoint": map[string]any{"port": 8000, "path": "/metrics"}},
	} {
		fix := written
		if name == "health-path" {
			fix = map[string]any{"initial_revision": map[string]any{
				"ports": http8000, "health_check": map[string]any{"port": 8000},
			}}
		}
		left(name, deployments, recipeOf(name, "deployment", map[string]any{"initialRevision": revision(extra)}, []any{}), fix)
	}
	left("route", deployments, recipeOf("route", "deployment", map[string]any{
		"routePort": 9000, "initialRevision": revision(map[string]any{"ports": []any{map[string]any{"port": 8000, "protocol": "HTTP"}}}),
	}, []any{}), map[string]any{"route_port": 8000})
	canary := map[string]any{"step_weight": 10}
	left("strategy", deployments, recipeOf("strategy", "deployment", map[string]any{
		"strategySettings": canary, "initialRevision": revision(nil),
	}, []any{}), map[string]any{"strategy": "canary", "strategy_settings": canary})
	mounted := []any{map[string]any{"name": "model", "type": "vfolder", "default_vfolder_id": weights, "target": map[string]any{"mount_destination": "/models"}}}
	left("model-strategy", models, recipeOf("model-strategy", "model_deployment", map[string]any{
		"strategySettings": canary, "initialRevision": revision(map[string]any{"runtimeVariantId": rv}),
	}, mounted), map[string]any{"strategy": "canary", "strategy_settings": canary})
	left("preset", models, recipeOf("preset", "model_deployment", map[string]any{"initialRevision": revision(map[string]any{
		"runtimeVariantId": rv, "presetValues": []any{map[string]any{"runtimeVariantPresetId": preset, "value": "x"}},
	})}, mounted), map[string]any{"initial_revision": map[string]any{"runtime_variant_id": other}})

	// A default folder in the trash is an input to choose, for every kind.
	trashed := map[string]string{
		"model": recipeOf("trash-model", "model_deployment",
			map[string]any{"initialRevision": revision(map[string]any{"runtimeVariantId": rv})}, mounted),
		"deployment": recipeOf("trash-deployment", "deployment", map[string]any{"initialRevision": revision(nil)}, mounted),
		"session":    recipeOf("trash-session", "session", map[string]any{"imageId": w.Image, "resources": []any{slot("cpu", "1")}}, mounted),
	}
	for kind, id := range trashed {
		require.Empty(t, suggest(id)[0].(map[string]any)["inputs_to_choose"], kind)
	}
	w.Exec(t, `UPDATE vfolders SET state = 'deleted', deleted_at = now() WHERE id = @id`, pgx.NamedArgs{"id": weights})
	paths := map[string]string{"model": models, "deployment": deployments, "session": "/v2/sessions"}
	for kind, id := range trashed {
		r := start(paths[kind], "trashed-"+kind, id, nil)
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", kind, r.body)
		assert.Equal(t, []any{"model"}, suggest(id)[0].(map[string]any)["inputs_to_choose"], kind)
	}
	chosen := map[string]any{"recipe_id": trashed["model"], "inputs": map[string]any{"model": spare}}
	wantStatus(t, "chosen", post("user", models, map[string]any{"project_id": w.Project, "name": "chosen", "recipe": chosen}), http.StatusCreated)
}
