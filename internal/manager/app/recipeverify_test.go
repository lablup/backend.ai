package app_test

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/manager/app"
)

func TestServerVerifiesARecipeDevice(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member})
	var h100 uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(),
		`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', 'H100', 80) RETURNING id`).Scan(&h100))

	graphql := func(token, query string, variables map[string]any) map[string]any {
		body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
		require.NoError(t, err)
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(body))
		wantStatus(t, "graphql", r, http.StatusOK)
		return r.body
	}
	data := func(body map[string]any, field string) map[string]any {
		require.Nil(t, body["errors"])
		return body["data"].(map[string]any)[field].(map[string]any)
	}
	made := data(graphql("admin", `mutation ($input: CreateRecipeInput!) { createRecipe(input: $input) {
		entityId currentRevision { configurations { fieldId } } } }`, map[string]any{"input": map[string]any{
		"name": "vllm", "kind": "SESSION", "scope": map[string]any{"projectId": project.String()},
		"commonSettings": map[string]any{"resources": []any{map[string]any{"slotName": "cuda.device", "quantity": "1"}}},
		"configurations": []any{map[string]any{"name": "h100", "deviceCondition": map[string]any{
			"type": "NAMED", "deviceModelIds": []string{h100.String()},
		}}},
	}}), "createRecipe")
	id := made["entityId"].(string)
	configuration := made["currentRevision"].(map[string]any)["configurations"].([]any)[0].(map[string]any)["fieldId"].(string)

	mark := func(token, operation string) map[string]any {
		return graphql(token, `mutation ($id: UUID!, $input: RecipeDeviceInput!) { `+operation+`(id: $id, input: $input) {
			fieldId status configurationId verifiedBy { entityId } verifiedAt } }`, map[string]any{
			"id": id, "input": map[string]any{"configurationId": configuration, "deviceModelId": h100.String()},
		})
	}
	code := func(body map[string]any) any {
		return body["errors"].([]any)[0].(map[string]any)["extensions"].(map[string]any)["code"]
	}
	refused := mark("user", "verifyRecipeDevice")
	require.Contains(t, code(refused), "forbidden")

	verified := data(mark("admin", "verifyRecipeDevice"), "verifyRecipeDevice")
	require.Equal(t, "VERIFIED", verified["status"])
	require.Equal(t, configuration, verified["configurationId"])
	require.Equal(t, admin.String(), verified["verifiedBy"].(map[string]any)["entityId"])
	require.NotEmpty(t, verified["verifiedAt"])
	read := data(graphql("user", `query ($id: UUID!) { recipe(id: $id) { currentRevision { revisionNumber
		deviceSupports { fieldId status configurationId verifiedBy { entityId } verifiedAt } } } }`,
		map[string]any{"id": id}), "recipe")["currentRevision"].(map[string]any)
	require.EqualValues(t, 1, read["revisionNumber"])
	support := read["deviceSupports"].([]any)[0].(map[string]any)
	require.Equal(t, verified["fieldId"], support["fieldId"])
	require.Equal(t, "VERIFIED", support["status"])

	removed := data(mark("admin", "unverifyRecipeDevice"), "unverifyRecipeDevice")
	require.Equal(t, "UNVERIFIED", removed["status"])
	require.Nil(t, removed["verifiedAt"])
	require.Nil(t, removed["verifiedBy"])

	// The same operations over REST answer the same support and the same errors.
	rest := func(token, operation string, body map[string]any) reply {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		return as(t, token).do(http.MethodPost, base+app.APIPrefix+"/v2/recipes/"+id+"/"+operation, string(b))
	}
	device := map[string]any{"configuration_id": configuration, "device_model_id": h100.String()}
	denied := rest("user", "verify-device", device)
	wantStatus(t, "verify by a member", denied, http.StatusForbidden)
	require.Equal(t, code(refused), denied.body["error_code"])
	marked := rest("admin", "verify-device", device)
	wantStatus(t, "verify", marked, http.StatusOK)
	require.Equal(t, "verified", marked.body["status"])
	require.Equal(t, verified["fieldId"], marked.body["id"])
	require.Equal(t, configuration, marked.body["configuration_id"])
	require.Equal(t, h100.String(), marked.body["device_model_id"])
	require.Equal(t, admin.String(), marked.body["verified_by_id"])
	require.NotEmpty(t, marked.body["verified_at"])
	again := rest("admin", "verify-device", device)
	require.Equal(t, marked.body, again.body)

	read = data(graphql("user", `query ($id: UUID!) { recipe(id: $id) { currentRevision { revisionNumber
		fieldId deviceSupports { fieldId status verifiedAt } } } }`, map[string]any{"id": id}), "recipe")["currentRevision"].(map[string]any)
	require.EqualValues(t, 1, read["revisionNumber"])
	listed := as(t, "user").do(http.MethodGet, base+app.APIPrefix+"/v2/recipe-revisions/"+read["fieldId"].(string)+"/device-supports", "")
	wantStatus(t, "list", listed, http.StatusOK)
	require.Equal(t, []any{marked.body}, listed.body["device_supports"])

	unmarked := rest("admin", "unverify-device", device)
	wantStatus(t, "unverify", unmarked, http.StatusOK)
	require.Equal(t, "unverified", unmarked.body["status"])
	require.Nil(t, unmarked.body["verified_at"])
	require.Nil(t, unmarked.body["verified_by_id"])
	require.Equal(t, unmarked.body, rest("admin", "unverify-device", device).body)

	// A device the configuration does not run on is the same error over both APIs.
	other := map[string]any{"configuration_id": configuration, "device_model_id": uuid.Must(uuid.NewV7()).String()}
	bad := rest("admin", "verify-device", other)
	wantStatus(t, "a device model that does not exist", bad, http.StatusBadRequest)
	viaGraphQL := graphql("admin", `mutation ($id: UUID!, $input: RecipeDeviceInput!) {
		verifyRecipeDevice(id: $id, input: $input) { fieldId } }`, map[string]any{
		"id": id, "input": map[string]any{"configurationId": configuration, "deviceModelId": other["device_model_id"]},
	})
	require.Equal(t, code(viaGraphQL), bad.body["error_code"])

	for action, want := range map[string]int{"verify_recipe": 7, "unverify_recipe": 3} {
		var n int
		require.NoError(t, pool.QueryRow(t.Context(),
			`SELECT count(*) FROM audit_logs WHERE action_name = $1 AND entity_id = $2`, action, id).Scan(&n))
		require.Equal(t, want, n, action)
	}
}
