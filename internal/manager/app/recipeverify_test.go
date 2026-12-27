package app_test

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/manager/app"
)

func TestServerVerifiesARecipeDevice(t *testing.T) {
	pool := dbtest.New(t)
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
	refused := mark("user", "verifyRecipeDevice")
	require.Contains(t, refused["errors"].([]any)[0].(map[string]any)["extensions"].(map[string]any)["code"], "forbidden")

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

	for action, want := range map[string]int{"verify_recipe": 2, "unverify_recipe": 1} {
		var n int
		require.NoError(t, pool.QueryRow(t.Context(),
			`SELECT count(*) FROM audit_logs WHERE action_name = $1 AND entity_id = $2`, action, id).Scan(&n))
		require.Equal(t, want, n, action)
	}
}
