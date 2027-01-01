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
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A recipe the create of its values would reject is saved, is not suggested, and starts when
// the request writes what is missing. An added revision is not judged by the values of the
// deployment. A default folder in the trash is an input to choose.
func TestServerSuggestsNoRecipeTheCreateRejects(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	w, post, made, configuration, slot := e.w, e.post, e.made, e.configuration, e.slot
	project := entity.NewID[entity.ProjectKind](w.Project)
	seed.NewRole(t, e.pool, seed.Role{
		Scope: project.Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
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
	presetOf := func(variantID uuid.UUID, name string, rank int) (id uuid.UUID) {
		w.Scan(t, &id, `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
			VALUES (@v, @n::text, @r, 'env', 'str', @n::text) RETURNING id`, pgx.NamedArgs{"v": variantID, "n": name, "r": rank})
		return id
	}
	preset, own, gone := presetOf(other, "p", 1), presetOf(rv, "own", 1), presetOf(rv, "gone", 2)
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
	var authenticated uuid.UUID
	w.Scan(t, &authenticated, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`)
	left("route", deployments, recipeOf("route", "deployment", map[string]any{
		"ingressFrontends": []any{map[string]any{"targetPort": 9000, "ingressGatewayGroupId": authenticated}}, "initialRevision": revision(map[string]any{"ports": []any{map[string]any{"port": 8000, "protocol": "HTTP"}}}),
	}, []any{}), map[string]any{"ingress_frontends": []any{map[string]any{"target_port": 8000, "ingress_gateway_group_id": authenticated}}})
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

	// A preset value or an input of a preset of the runtime variant.
	of := func(presetID uuid.UUID, required bool, more map[string]any) []any {
		in := map[string]any{"name": "p", "type": "text", "required": required, "target": map[string]any{"runtime_variant_preset_id": presetID}}
		for k, v := range more {
			in[k] = v
		}
		return append([]any{in}, mounted...)
	}
	presetRecipe := func(name string, presetID uuid.UUID, inputs []any) string {
		extra := map[string]any{"runtimeVariantId": rv}
		if presetID != uuid.Nil {
			extra["presetValues"] = []any{map[string]any{"runtimeVariantPresetId": presetID}}
		}
		return recipeOf(name, "model_deployment", map[string]any{"initialRevision": revision(extra)}, inputs)
	}
	given := func(name, recipeID string) reply {
		return post("user", models, map[string]any{"project_id": w.Project, "name": name,
			"recipe": map[string]any{"recipe_id": recipeID, "inputs": map[string]any{"p": "x"}}})
	}
	toChoose := func(name, recipeID string) any {
		got := suggest(recipeID)
		require.Len(t, got, 1, name)
		return got[0].(map[string]any)["inputs_to_choose"]
	}
	never := func(name, recipeID string) {
		t.Helper()
		r := given(name, recipeID)
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", name, r.body)
		assert.Empty(t, suggest(recipeID), name)
	}
	never("input-other-variant", presetRecipe("input-other-variant", uuid.Nil, of(preset, true, nil)))

	deleted := presetRecipe("input-deleted", uuid.Nil, of(gone, true, nil))
	w.Exec(t, `DELETE FROM runtime_variant_presets WHERE id = @id`, pgx.NamedArgs{"id": gone})
	never("input-deleted", deleted)

	optional := presetRecipe("input-optional", uuid.Nil, of(preset, false, nil))
	assert.Empty(t, toChoose("input-optional", optional))
	wantStatus(t, "input-optional", start(models, "input-optional", optional, nil), http.StatusCreated)

	left("no-value", models, presetRecipe("no-value", own, mounted), map[string]any{"initial_revision": map[string]any{
		"preset_values": []any{map[string]any{"runtime_variant_preset_id": own, "value": "x"}},
	}})

	filled := presetRecipe("input-filled", own, of(own, true, nil))
	assert.Equal(t, []any{"p"}, toChoose("input-filled", filled))
	wantStatus(t, "input-filled", given("input-filled", filled), http.StatusCreated)

	defaulted := presetRecipe("input-default", own, of(own, false, map[string]any{"default": "x"}))
	assert.Empty(t, toChoose("input-default", defaulted))
	wantStatus(t, "input-default", start(models, "input-default", defaulted, nil), http.StatusCreated)

	// An optional input that alone fills a value the create needs is an input to choose.
	optionalValue := presetRecipe("optional-value", own, of(own, false, nil))
	assert.Equal(t, []any{"p"}, toChoose("optional-value", optionalValue))
	wantStatus(t, "optional-value empty", start(models, "optional-value-empty", optionalValue, nil), http.StatusBadRequest)
	wantStatus(t, "optional-value", given("optional-value", optionalValue), http.StatusCreated)

	written2 := recipeOf("optional-written", "model_deployment", map[string]any{"initialRevision": revision(map[string]any{
		"runtimeVariantId": rv, "presetValues": []any{map[string]any{"runtimeVariantPresetId": own, "value": "x"}},
	})}, of(own, false, nil))
	assert.Empty(t, toChoose("optional-written", written2))
	wantStatus(t, "optional-written", start(models, "optional-written", written2, nil), http.StatusCreated)

	optionalModel := recipeOf("optional-model", "model_deployment",
		map[string]any{"initialRevision": revision(map[string]any{"runtimeVariantId": rv})},
		[]any{map[string]any{"name": "model", "type": "vfolder", "target": map[string]any{"mount_destination": "/models"}}})
	assert.Equal(t, []any{"model"}, toChoose("optional-model", optionalModel))
	wantStatus(t, "optional-model empty", start(models, "optional-model-empty", optionalModel, nil), http.StatusBadRequest)
	wantStatus(t, "optional-model", post("user", models, map[string]any{"project_id": w.Project, "name": "optional-model",
		"recipe": map[string]any{"recipe_id": optionalModel, "inputs": map[string]any{"model": spare}}}), http.StatusCreated)

	// A value the create needs that no setting and no input gives.
	const sessions = "/v2/sessions"
	command := map[string]any{"startupCommand": "run"}
	sessionOf := func(name string, common map[string]any, configurations ...any) string {
		settings := map[string]any{"imageId": w.Image, "resources": []any{slot("cpu", "1")}}
		for k, v := range common {
			settings[k] = v
		}
		if len(configurations) == 0 {
			configurations = []any{configuration("cpu", cpu, map[string]any{})}
		}
		return made(name, "session", settings, []any{}, configurations...)
	}
	left("batch-no-command", sessions, sessionOf("batch-no-command", map[string]any{"sessionType": "BATCH"}),
		map[string]any{"batch": map[string]any{"startup_command": "run"}})
	left("batch-no-type", sessions, sessionOf("batch-no-type", map[string]any{"batch": command}),
		map[string]any{"session_type": "batch"})
	left("interpolation", sessions, sessionOf("interpolation", map[string]any{"interpolation": map[string]any{}}),
		map[string]any{"interpolation": map[string]any{"delimiters": []any{map[string]any{"start": "{", "end": "}"}}}})
	left("no-variant", models, recipeOf("no-variant", "model_deployment",
		map[string]any{"initialRevision": revision(nil)}, mounted),
		map[string]any{"initial_revision": map[string]any{"runtime_variant_id": rv}})
	left("no-folder", models, recipeOf("no-folder", "model_deployment",
		map[string]any{"initialRevision": revision(map[string]any{"runtimeVariantId": rv})}, []any{}),
		map[string]any{"initial_revision": map[string]any{"model_mount_config": map[string]any{"vfolder_id": spare}}})
	// A configuration that cannot start leaves the next one to a start with a name alone.
	ordered := sessionOf("ordered", nil,
		configuration("batch", cpu, map[string]any{"sessionType": "BATCH"}),
		configuration("interactive", cpu, map[string]any{"sessionType": "INTERACTIVE"}))
	require.Len(t, suggest(ordered), 1)
	wantStatus(t, "ordered", start(sessions, "ordered", ordered, nil), http.StatusCreated)

	// An added revision takes no strategy and no route port, so they are not judged.
	base := start(deployments, "base", recipeOf("base", "deployment", map[string]any{"initialRevision": revision(nil)}, []any{}), nil)
	wantStatus(t, "base", base, http.StatusCreated)
	deploymentID := base.body["id"].(string)
	for name, common := range map[string]map[string]any{
		"add-strategy": {"strategySettings": canary, "initialRevision": revision(nil)},
		"add-route": {"ingressFrontends": []any{map[string]any{"targetPort": 9000, "ingressGatewayGroupId": authenticated}}, "initialRevision": revision(map[string]any{
			"ports": []any{map[string]any{"port": 8000, "protocol": "HTTP"}},
		})},
	} {
		id := recipeOf(name, "deployment", common, []any{})
		r := post("user", "/v2/recipes/suggestions", map[string]any{"recipe_id": id, "deployment_id": deploymentID})
		wantStatus(t, name+" suggestions", r, http.StatusOK)
		assert.NotEmpty(t, r.body["suggestions"], name)
		wantStatus(t, name, post("user", deployments+"/"+deploymentID+"/revisions",
			map[string]any{"recipe": map[string]any{"recipe_id": id}}), http.StatusCreated)
	}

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
