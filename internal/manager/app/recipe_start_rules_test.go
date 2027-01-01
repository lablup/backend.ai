package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// The combination a start takes fits the final values of the request, and a refusal tells why.
func TestServerChecksTheFinalValuesOfARecipeStart(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	w, post, made, configuration, slot := e.w, e.post, e.made, e.configuration, e.slot
	cpu := map[string]any{"type": "cpu"}
	h100 := map[string]any{"type": "named", "device_model_ids": []any{e.model}}
	cpuSlots := []any{slot("cpu", "1")}
	gpuSlots := []any{slot("cpu", "1"), slot("cuda.device", "1")}
	restSlot := func(name string) map[string]any { return map[string]any{"slot_name": name, "quantity": "1"} }
	using := func(recipeID string) map[string]any { return map[string]any{"recipe_id": recipeID} }
	started := func(name string, input map[string]any) any {
		input["project_id"], input["name"] = w.Project, name
		r := post("user", "/v2/sessions", input)
		wantStatus(t, name, r, http.StatusCreated)
		return r.body["id"]
	}
	refused := func(name string, input map[string]any, contains string) {
		input["project_id"], input["name"] = w.Project, name
		r := post("user", "/v2/sessions", input)
		require.Equal(t, http.StatusBadRequest, r.status, "%s: %v", name, r.body)
		require.Contains(t, e.text(r.body), contains, name)
	}
	ports := func(sessionID any) []int32 {
		var out []int32
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT preopen_ports FROM kernel_groups WHERE session_id = $1`, sessionID).Scan(&out))
		return out
	}

	// An empty list of the request replaces that of the recipe, over both APIs.
	opened := made("ports", "session", map[string]any{"imageId": w.Image, "resources": cpuSlots, "preopenPorts": []any{8080}}, []any{},
		configuration("cpu", cpu, map[string]any{}))
	require.Equal(t, []int32{8080}, ports(started("kept", map[string]any{"recipe": using(opened)})))
	require.Empty(t, ports(started("emptied", map[string]any{"recipe": using(opened), "preopen_ports": []any{}})))
	r := post("user", "/admin/gql", map[string]any{
		"query": `mutation ($input: CreateSessionInput!) { createSession(input: $input) { entityId } }`,
		"variables": map[string]any{"input": map[string]any{
			"projectId": w.Project, "name": "emptied-gql", "preopenPorts": []any{}, "recipe": map[string]any{"recipeId": opened},
		}},
	})
	require.Nil(t, r.body["errors"], e.text(r.body))
	require.Empty(t, ports(r.body["data"].(map[string]any)["createSession"].(map[string]any)["entityId"]))

	// A request that cannot be merged with one configuration leaves the others.
	mixed := made("mixed", "session", map[string]any{"imageId": w.Image, "resources": cpuSlots}, []any{},
		configuration("grouped", cpu, map[string]any{"kernelGroups": []any{map[string]any{"role": "main", "imageId": w.Image, "resources": cpuSlots}}}),
		configuration("flat", cpu, map[string]any{}))
	id := started("flat", map[string]any{"recipe": using(mixed), "image_id": w.Image})
	var chosen uuid.UUID
	w.Scan(t, &chosen, `SELECT recipe_configuration_id FROM sessions WHERE id = @id`, pgx.NamedArgs{"id": id})
	require.Equal(t, e.configurationID(mixed, "flat"), chosen.String())
	refused("grouped", map[string]any{
		"recipe": map[string]any{"recipe_id": mixed, "configuration_id": e.configurationID(mixed, "grouped")}, "image_id": w.Image,
	}, "kernelGroups")

	// The GPU request of the final values fits the device condition.
	plain := made("cpu", "session", map[string]any{"imageId": w.Image, "resources": cpuSlots}, []any{}, configuration("cpu", cpu, map[string]any{}))
	refused("gpu-on-cpu", map[string]any{"recipe": using(plain), "resources": []any{restSlot("cpu"), restSlot("cuda.device")}},
		"a CPU configuration requests no GPU")
	gpu := made("gpu", "session", map[string]any{"imageId": w.Image, "resources": gpuSlots}, []any{}, configuration("h100", h100, map[string]any{}))
	refused("cpu-on-gpu", map[string]any{"recipe": using(gpu), "resources": []any{restSlot("cpu")}}, "a configuration for a GPU requests one")

	// Every GPU kernel group gets one device model.
	var other uuid.UUID
	w.Scan(t, &other, `INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', 'A100', 85899345920) RETURNING id`)
	w.GPUAgent(t, w.Group, 2, "85899345920")
	w.Exec(t, `UPDATE agent_devices SET device_model_id = @id WHERE device_model_id IS NULL`, pgx.NamedArgs{"id": other})
	w.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) SELECT id, @mem, 549755813888 FROM agents
		ON CONFLICT DO NOTHING`, pgx.NamedArgs{"mem": w.Mem})
	asking := func(role string, model uuid.UUID) map[string]any {
		return map[string]any{"role": role, "image_id": w.Image, "resources": []any{restSlot("cpu"), restSlot("cuda.device")}, "device_model_id": model}
	}
	refused("two-models", map[string]any{"recipe": using(gpu), "kernel_groups": []any{asking("main", e.model), asking("sub", other)}},
		"two device models")

	// What a configuration lacks is told.
	bare := made("bare", "session", map[string]any{"resources": cpuSlots}, []any{}, configuration("cpu", cpu, map[string]any{}))
	refused("no-image", map[string]any{"recipe": using(bare)}, "cpu: no image")
	w.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name = 'mem'`)
	refused("no-mem", map[string]any{"recipe": using(plain)}, "the resource slot mem is required")
	w.Exec(t, `UPDATE resource_slot_types SET required = false WHERE slot_name = 'mem'`)

	// A group that takes its resources from a session profile with no GPU gets no device model.
	var profile uuid.UUID
	w.Scan(t, &profile, `INSERT INTO session_profiles (name, kernel_image_id) VALUES ('cpu-only', @image) RETURNING id`, pgx.NamedArgs{"image": w.Image})
	w.Exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity) VALUES (@id, @cpu, 1)`,
		pgx.NamedArgs{"id": profile, "cpu": w.CPU})
	w.Exec(t, `UPDATE resource_groups SET session_profile_id = @id WHERE id = @group`, pgx.NamedArgs{"id": profile, "group": w.Group})
	half := made("half", "session", map[string]any{"imageId": w.Image}, []any{}, configuration("h100", h100, map[string]any{
		"kernelGroups": []any{
			map[string]any{"role": "main", "imageId": w.Image, "resources": gpuSlots},
			map[string]any{"role": "sub", "imageId": w.Image},
		},
	}))
	id = started("half", map[string]any{"recipe": using(half)})
	var models []string
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT array_agg(role || ':' || coalesce(device_model_id::text, '') ORDER BY role)
		FROM kernel_groups WHERE session_id = $1`, id).Scan(&models))
	require.Equal(t, []string{"main:" + e.model.String(), "sub:"}, models)
}

// A start without the CREATE of a session is recorded once as denied, as a create without a
// recipe is.
func TestServerRecordsADeniedRecipeStart(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	recipeID := e.made("plain", "session", map[string]any{"imageId": e.w.Image, "resources": []any{e.slot("cpu", "1")}}, []any{},
		e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
	var domain, project uuid.UUID
	e.w.Scan(t, &domain, `SELECT domain_id FROM projects WHERE id = @id`, pgx.NamedArgs{"id": e.w.Project})
	e.w.Scan(t, &project, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES (@domain, 'elsewhere', 'general', 'ready', '{}', '{}', 'pp') RETURNING id`, pgx.NamedArgs{"domain": domain})
	denied := func() (n int) {
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'create_session' AND status = 'denied'`).Scan(&n))
		return n
	}
	for i, input := range []map[string]any{
		{"image_id": e.w.Image},
		{"recipe": map[string]any{"recipe_id": recipeID}},
	} {
		input["project_id"], input["name"] = project, "denied"
		r := e.post("user", "/v2/sessions", input)
		require.Equal(t, http.StatusForbidden, r.status, "%v", r.body)
		require.Equal(t, i+1, denied())
	}
}
