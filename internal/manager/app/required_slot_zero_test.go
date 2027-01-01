package app_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// requiredEnv is the recipe start env where cpu and mem are required slots.
func requiredEnv(t *testing.T) recipeStartEnv {
	t.Helper()
	e := newRecipeStartEnv(t)
	e.w.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem')`)
	return e
}

// A session that asks a required slot as 0 is refused over both APIs with the name of the slot.
// A slot that is not required may be 0.
func TestServerRefusesASessionThatRequestsZeroOfARequiredSlot(t *testing.T) {
	t.Parallel()
	e := requiredEnv(t)
	restSlot := func(name, quantity string) map[string]any {
		return map[string]any{"slot_name": name, "quantity": quantity}
	}
	input := func(cpu, mem string, key func(string, string) map[string]any) []any {
		return []any{key("cpu", cpu), key("mem", mem), key("cuda.mem", "0")}
	}
	for _, tc := range []struct{ name, cpu, mem, refused string }{
		{"cpu", "0", "1073741824", "cpu"},
		{"mem", "1", "0", "mem"},
		{"rounded", "0.0000004", "1073741824", "cpu"},
		{"decimals", "1", "0.000", "mem"},
	} {
		r := e.post("user", "/v2/sessions", map[string]any{
			"project_id": e.w.Project, "name": "rest-" + tc.name, "image_id": e.w.Image,
			"resources": input(tc.cpu, tc.mem, restSlot),
		})
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", tc.name, r.body)
		require.Contains(t, e.text(r.body), "required resource slot "+tc.refused+" is requested as 0", tc.name)

		r = e.post("user", "/admin/gql", map[string]any{
			"query": `mutation ($input: CreateSessionInput!) { createSession(input: $input) { entityId } }`,
			"variables": map[string]any{"input": map[string]any{
				"projectId": e.w.Project, "name": "gql-" + tc.name, "imageId": e.w.Image,
				"resources": input(tc.cpu, tc.mem, e.slot),
			}},
		})
		require.Contains(t, e.text(r.body["errors"]), "required resource slot "+tc.refused+" is requested as 0", tc.name)
		require.Contains(t, e.text(r.body["errors"]), "bad-request", tc.name)
	}

	r := e.post("user", "/v2/sessions", map[string]any{
		"project_id": e.w.Project, "name": "no-gpu", "image_id": e.w.Image,
		"resources": input("1", "1073741824", restSlot),
	})
	wantStatus(t, "cuda.mem 0", r, http.StatusCreated)
}

// A recipe that asks a required slot as 0 is not saved. One saved before the slot was required
// is read and deleted as before, is not suggested to start now, and a start of it is refused.
func TestServerRefusesARecipeThatRequestsZeroOfARequiredSlot(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	cpuCondition := map[string]any{"type": "cpu"}
	zero := func(q string) map[string]any {
		return map[string]any{"imageId": e.w.Image, "resources": []any{e.slot("cpu", q), e.slot("mem", "1073741824")}}
	}
	e.w.Exec(t, `UPDATE resource_slot_types SET required = false WHERE slot_name IN ('cpu', 'mem')`)
	stored := e.made("stored", "session", zero("0"), []any{}, e.configuration("cpu", cpuCondition, map[string]any{}))
	suggest := func() reply {
		r := e.post("user", "/v2/recipes/suggestions", map[string]any{"recipe_id": stored, "project_id": e.w.Project})
		wantStatus(t, "suggestions", r, http.StatusOK)
		return r
	}
	require.NotEmpty(t, suggest().body["suggestions"])
	e.w.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem')`)

	body := func(name, kind string, common, settings map[string]any) map[string]any {
		return map[string]any{
			"name": name, "kind": kind, "scope": map[string]any{"project_id": e.w.Project},
			"common_settings": common, "inputs": []any{}, "configurations": []any{e.configuration("cpu", cpuCondition, settings)},
		}
	}
	revision := func(q string) map[string]any {
		return map[string]any{"initialRevision": map[string]any{"imageId": e.w.Image, "resourceSlots": []any{e.slot("cpu", q)}}}
	}
	for name, in := range map[string]map[string]any{
		"common":        body("zero", "session", zero("0"), map[string]any{}),
		"configuration": body("zero", "session", zero("1"), zero("0.0")),
		"deployment":    body("zero", "deployment", map[string]any{}, revision("0")),
	} {
		r := e.post("admin", "/v2/recipes", in)
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", name, r.body)
		require.Contains(t, e.text(r.body), "required resource slot cpu is requested as 0", name)
	}

	added := e.post("admin", "/v2/recipes/"+stored+"/revisions", map[string]any{
		"common_settings": zero("0"), "inputs": []any{}, "configurations": []any{e.configuration("cpu", cpuCondition, map[string]any{})},
	})
	require.Equal(t, http.StatusBadRequest, added.status, "%v", added.body)
	require.Contains(t, e.text(added.body), "required resource slot cpu is requested as 0")

	url := e.base + app.APIPrefix + "/v2/recipes/" + stored
	got := as(t, "admin").do(http.MethodGet, url, "")
	wantStatus(t, "read", got, http.StatusOK)

	r := suggest()
	require.Empty(t, r.body["suggestions"], e.text(r.body))

	r = e.post("user", "/v2/sessions", map[string]any{"project_id": e.w.Project, "name": "stored", "recipe": map[string]any{"recipe_id": stored}})
	require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
	var n int
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions`).Scan(&n))
	require.Zero(t, n)

	wantStatus(t, "delete", e.post("admin", "/v2/recipes/"+stored+"/delete", map[string]any{}), http.StatusOK)
}

// A session started from a template stored before its slot was required is refused.
func TestServerRefusesASessionOfAStoredTemplateWithZeroOfARequiredSlot(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	e.w.Exec(t, `UPDATE resource_slot_types SET required = false WHERE slot_name IN ('cpu', 'mem')`)
	var template uuid.UUID
	e.w.Scan(t, &template, `WITH t AS (INSERT INTO session_templates (name, domain_id, project_id, user_id, session_type, cluster_mode, state)
		SELECT 'zero', domain_id, id, @user, 'interactive', 'single-node', 'ready' FROM projects WHERE id = @project RETURNING id)
		INSERT INTO session_template_kernel_groups (session_template_id, role, replica_count, image_id)
		SELECT t.id, 'main', 1, @image FROM t RETURNING session_template_id`,
		pgx.NamedArgs{"user": e.w.User, "project": e.w.Project, "image": e.w.Image})
	e.w.Exec(t, `INSERT INTO session_template_kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity)
		SELECT g.id, t.id, CASE t.slot_name WHEN 'cpu' THEN 0 ELSE 1073741824 END
		FROM session_template_kernel_groups g, resource_slot_types t WHERE g.session_template_id = @id AND t.slot_name IN ('cpu', 'mem')`,
		pgx.NamedArgs{"id": template})
	e.w.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem')`)
	project := entity.NewID[entity.ProjectKind](e.w.Project)
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.SessionTemplateKind](template).Runtime(), []entity.RuntimeID{project.Runtime()})
	}))
	seed.NewRole(t, e.pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](e.w.User)},
		Grants: []seed.Grant{{On: entity.SessionTemplateKind{}.Type(), Perm: rbac.PermissionRead}}})

	r := e.post("user", "/v2/sessions", map[string]any{"project_id": e.w.Project, "name": "stored", "session_template_id": template})
	require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
	require.Contains(t, e.text(r.body), "required resource slot cpu is requested as 0")
}

// Where cuda.mem is required, cuda.mem 0 beside a GPU asked as devices or shares is taken by a
// session create and by the save of a recipe and of a template. Without a GPU each refuses it.
// A 0 of the common settings that every configuration replaces does not keep a recipe out.
func TestServerJudgesTheRequiredSlotsOfTheWholeRequest(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	e.w.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem', 'cuda.mem')`)
	e.w.Exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cuda.device', 'count'), ('cuda.shares', 'count') ON CONFLICT DO NOTHING`)
	user := entity.NewID[entity.UserKind](e.w.User)
	for _, scope := range []entity.RuntimeID{entity.NewID[entity.ProjectKind](e.w.Project).Runtime(), user.Runtime()} {
		seed.NewRole(t, e.pool, seed.Role{Scope: scope, Users: []entity.UserID{user},
			Grants: []seed.Grant{{On: entity.SessionTemplateKind{}.Type(), Perm: rbac.PermissionCreate}}})
	}
	slots := func(gpu ...any) []any {
		return append([]any{e.slot("cpu", "1"), e.slot("mem", "1073741824"), e.slot("cuda.mem", "0")}, gpu...)
	}
	saves := func(name string, resources []any) map[string]reply {
		restSlots := make([]any, len(resources))
		for i, r := range resources {
			m, ok := r.(map[string]any)
			require.True(t, ok)
			restSlots[i] = map[string]any{"slot_name": m["slotName"], "quantity": m["quantity"]}
		}
		condition := map[string]any{"type": "cpu"}
		if len(resources) > 3 {
			condition = map[string]any{"type": "named", "device_model_ids": []any{e.model}}
		}
		return map[string]reply{
			"session": e.post("user", "/v2/sessions", map[string]any{
				"project_id": e.w.Project, "name": name, "image_id": e.w.Image, "resources": restSlots,
			}),
			"recipe": e.post("admin", "/v2/recipes", map[string]any{
				"name": name, "kind": "session", "scope": map[string]any{"project_id": e.w.Project}, "inputs": []any{},
				"common_settings": map[string]any{"imageId": e.w.Image, "resources": resources},
				"configurations":  []any{e.configuration("one", condition, map[string]any{})},
			}),
			"template": e.post("user", "/v2/session-templates", map[string]any{
				"project_id": e.w.Project, "name": name, "session_type": "interactive", "cluster_mode": "single-node",
				"kernel_groups": []any{map[string]any{"role": "main", "replica_count": 1, "resource_slots": restSlots}},
			}),
		}
	}
	for name, resources := range map[string][]any{
		"device": slots(e.slot("cuda.device", "1")),
		"shares": slots(e.slot("cuda.shares", "1")),
	} {
		for at, r := range saves(name, resources) {
			wantStatus(t, name+" "+at, r, http.StatusCreated)
		}
	}
	for at, r := range saves("none", slots()) {
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", at, r.body)
		// A session create drops the 0 of a GPU slot, so it names the slot as one left out.
		why := "required resource slot cuda.mem is requested as 0"
		if at == "session" {
			why = "does not request the required slot cuda.mem"
		}
		require.Contains(t, e.text(r.body), why, at)
	}

	// A GPU of 0 beside other slots, as a deployment revision refuses it too.
	for i, name := range []string{"cuda.device", "cuda.shares"} {
		r := e.post("user", "/v2/sessions", map[string]any{
			"project_id": e.w.Project, "name": "zero-" + strconv.Itoa(i), "image_id": e.w.Image,
			"resources": []any{
				map[string]any{"slot_name": "cpu", "quantity": "1"}, map[string]any{"slot_name": "mem", "quantity": "1073741824"},
				map[string]any{"slot_name": name, "quantity": "0"},
			},
		})
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", name, r.body)
		require.Contains(t, e.text(r.body), "does not request the required slot cuda.mem", name)
	}

	e.w.Exec(t, `UPDATE resource_slot_types SET required = false WHERE slot_name = 'cuda.mem'`)
	settings := func(cpu string) map[string]any {
		return map[string]any{"imageId": e.w.Image, "resources": []any{e.slot("cpu", cpu), e.slot("mem", "1073741824")}}
	}
	cpu := map[string]any{"type": "cpu"}
	body := func(configurations ...any) map[string]any {
		return map[string]any{
			"name": "overridden", "kind": "session", "scope": map[string]any{"project_id": e.w.Project},
			"common_settings": settings("0"), "inputs": []any{}, "configurations": configurations,
		}
	}
	second := e.configuration("b", cpu, map[string]any{})
	second["order"] = 1
	r := e.post("admin", "/v2/recipes", body(e.configuration("a", cpu, settings("1")), second))
	require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
	require.Contains(t, e.text(r.body), "configurations.b: the required resource slot cpu is requested as 0")

	stored := e.made("overridden", "session", settings("0"), []any{}, e.configuration("a", cpu, settings("1")))
	wantStatus(t, "start", e.post("user", "/v2/sessions", map[string]any{
		"project_id": e.w.Project, "name": "overridden", "recipe": map[string]any{"recipe_id": stored},
	}), http.StatusCreated)
}
