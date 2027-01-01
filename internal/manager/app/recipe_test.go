package app_test

import (
	"encoding/json/v2"
	"net/http"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// A recipe the store saved is read over GraphQL.
func TestServerServesARecipe(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	base := startedServerOn(t, pool)

	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	store, err := recipestore.New(recipestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)
	creator := seed.NewUser(t, pool, seed.User{Domain: seed.NewDomain(t, pool, seed.Domain{})})
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: creator, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))

	model := func(name string) devicemodelentity.DeviceModelID {
		var id uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(),
			`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`, name).Scan(&id))
		return entity.NewID[devicemodelentity.Kind](id)
	}
	settings := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindSession, []byte(raw))
		require.NoError(t, err)
		return s
	}
	configuration := func(name string, order int32, id devicemodelentity.DeviceModelID) recipe.Configuration {
		return recipe.Configuration{Name: name, Order: order, Settings: settings(`{"tag":"` + name + `"}`), Condition: recipe.DeviceCondition{
			Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{id},
		}}
	}
	h100, a100 := model("H100"), model("A100")
	made, err := store.Create(ctx, recipe.CreateInput{
		Name: "vllm", Kind: recipe.KindSession, ScopeType: recipe.ScopePublic,
		Common: settings(`{"resources":[{"slotName":"cuda.device","quantity":"1"}]}`),
		Inputs: []recipe.Input{{Name: "mode", Type: recipe.InputText, Default: []byte(`"fast"`), Target: recipe.Target{Environ: new("MODE")}}},
		Configurations: []recipe.Configuration{
			configuration("h100", 1, h100), configuration("a100", 2, a100),
		},
	})
	require.NoError(t, err)

	query := func(token, q string) reply {
		b, err := json.Marshal(map[string]any{"query": q})
		require.NoError(t, err)
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
		wantStatus(t, q, r, http.StatusOK)
		return r
	}
	text := func(r reply) string {
		b, err := json.Marshal(r.body, json.Deterministic(true))
		require.NoError(t, err)
		return string(b)
	}
	const fields = `{ name kind scopeType state project { entityId } creator { entityId } currentRevision { id revisionNumber commonSettings
		inputs { name type default target { environ } }
		configurations { id name order settings deviceCondition { type deviceModels { displayName } minMemory { expr } } }
		deviceSupports { id status deviceModel { displayName } } } }`
	read := `{ recipe(id: "` + made.ID.String() + `") ` + fields + ` }`
	got := query("admin", read)
	require.Nil(t, got.body["errors"], text(got))
	data := got.body["data"].(map[string]any)["recipe"].(map[string]any)
	require.Equal(t, "PUBLIC", data["scopeType"])
	require.Equal(t, creator.String(), data["creator"].(map[string]any)["entityId"])
	revision := data["currentRevision"].(map[string]any)
	configurations := revision["configurations"].([]any)
	require.Len(t, configurations, 2)
	for i, name := range []string{"h100", "a100"} {
		require.Equal(t, name, configurations[i].(map[string]any)["name"])
	}
	supports := revision["deviceSupports"].([]any)
	require.Len(t, supports, 2)
	for _, s := range supports {
		require.Equal(t, "UNVERIFIED", s.(map[string]any)["status"])
	}

	for _, node := range []any{revision, configurations[1], supports[0]} {
		id := node.(map[string]any)["id"].(string)
		r := query("admin", `{ node(id: "`+id+`") { id } }`)
		require.Contains(t, text(r), id)
	}

	require.Contains(t, text(query("user", read)), "recipe_read_forbidden")
	missing := `{ recipe(id: "` + uuid.Must(uuid.NewV7()).String() + `") { name } }`
	require.Contains(t, text(query("user", missing)), "recipe_read_forbidden")
	require.Contains(t, text(query("admin", missing)), "recipe_read_not-found")

	_, err = pool.Exec(t.Context(), `DELETE FROM device_models WHERE id = $1`, h100)
	require.NoError(t, err)
	got = query("admin", read)
	require.Contains(t, text(got), `"deviceModels":[],`)
}

// A project member with the CREATE of recipes creates one over GraphQL and reads it back.
func TestServerCreatesARecipe(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	other := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: recipe.Type(), Perm: rbac.PermissionCreate},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member})

	model := func(name string) string {
		var id uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(),
			`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`, name).Scan(&id))
		return id.String()
	}
	h100, a100 := model("H100"), model("A100")
	query := func(token, q string, variables map[string]any) string {
		b, err := json.Marshal(map[string]any{"query": q, "variables": variables})
		require.NoError(t, err)
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
		wantStatus(t, q, r, http.StatusOK)
		out, err := json.Marshal(r.body, json.Deterministic(true))
		require.NoError(t, err)
		return string(out)
	}
	const create = `mutation ($input: CreateRecipeInput!) { createRecipe(input: $input) { entityId scopeType
		currentRevision { configurations { name order } deviceSupports { status } } } }`
	// input is a recipe of the scope with a configuration for H100 and one for A100.
	input := func(name string, scope map[string]any) map[string]any {
		configuration := func(name, tag, id string) map[string]any {
			return map[string]any{"name": name, "settings": map[string]any{"tag": tag},
				"deviceCondition": map[string]any{"type": "NAMED", "deviceModelIds": []string{id}}}
		}
		return map[string]any{"input": map[string]any{
			"name": name, "kind": "SESSION", "scope": scope,
			"commonSettings": map[string]any{"resources": []any{map[string]any{"slotName": "cuda.device", "quantity": "1"}}},
			"inputs":         []any{map[string]any{"name": "mode", "type": "TEXT", "default": "fast", "target": map[string]any{"environ": "MODE"}}},
			"configurations": []any{configuration("h100", "fp8", h100), configuration("a100", "bf16", a100)},
		}}
	}
	inProject := map[string]any{"projectId": project.String()}

	got := query("user", create, input("vllm", inProject))
	require.NotContains(t, got, `"errors"`)
	require.Contains(t, got, `"scopeType":"PROJECT"`)
	var recipeID uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id FROM recipes`).Scan(&recipeID))
	read := query("user", `{ recipe(id: "`+recipeID.String()+`") { currentRevision {
		configurations { name order settings } deviceSupports { status } } } }`, nil)
	require.Contains(t, read, `"configurations":[{"name":"h100","order":0,"settings":{"tag":"fp8"}},{"name":"a100","order":1,"settings":{"tag":"bf16"}}]`)
	require.Contains(t, read, `"deviceSupports":[{"status":"UNVERIFIED"},{"status":"UNVERIFIED"}]`)

	for name, c := range map[string]struct {
		token string
		scope map[string]any
		want  string
	}{
		"a public recipe by a member":   {"user", map[string]any{"public": true}, "recipe_create_forbidden"},
		"another project":               {"user", map[string]any{"projectId": uuid.Must(uuid.NewV7()).String()}, "recipe_create_forbidden"},
		"the recipe of another user":    {"user", map[string]any{"userId": other.String()}, "recipe_create_forbidden"},
		"a user that does not exist":    {"user", map[string]any{"userId": uuid.Must(uuid.NewV7()).String()}, "recipe_create_forbidden"},
		"public false":                  {"admin", map[string]any{"public": false}, "scope: public is true"},
		"two scopes":                    {"admin", map[string]any{"public": true, "projectId": project.String()}, "request_validate_bad-request"},
		"no scope":                      {"admin", map[string]any{}, "request_validate_bad-request"},
		"a public recipe by superadmin": {"admin", map[string]any{"public": true}, `"scopeType":"PUBLIC"`},
	} {
		require.Contains(t, query(c.token, create, input(name, c.scope)), c.want, name)
	}

	rejected := input("rejected", inProject)
	rejected["input"].(map[string]any)["commonSettings"] = map[string]any{"name": "n"}
	require.Contains(t, query("user", create, rejected), "common: name cannot be written")
	rejected = input("rejected", inProject)
	rejected["input"].(map[string]any)["configurations"].([]any)[1].(map[string]any)["settings"] = map[string]any{
		"mounts": []any{map[string]any{"vfolderId": uuid.Must(uuid.NewV7()).String()}},
	}
	require.Contains(t, query("user", create, rejected), "configurations.a100: mounts.0.vfolderId cannot be written")
	// A required object left out of a variable, or null in it, is refused before the resolver.
	object := func(input map[string]any, field string) map[string]any {
		switch field {
		case "scope":
			return input
		case "target":
			return input["inputs"].([]any)[0].(map[string]any)
		}
		return input["configurations"].([]any)[0].(map[string]any)
	}
	for _, field := range []string{"scope", "target", "deviceCondition"} {
		for _, null := range []bool{false, true} {
			rejected = input("rejected", inProject)
			at := object(rejected["input"].(map[string]any), field)
			if null {
				at[field] = nil
			} else {
				delete(at, field)
			}
			b, err := json.Marshal(map[string]any{"query": create, "variables": rejected})
			require.NoError(t, err)
			r := as(t, "user").do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
			wantStatus(t, field, r, http.StatusUnprocessableEntity)
			got, err := json.Marshal(r.body, json.Deterministic(true))
			require.NoError(t, err)
			require.Contains(t, string(got), "request_parse_bad-request", field)
			require.Contains(t, string(got), field)
		}
	}
	// The member reads no image, so it is not told whether one exists.
	rejected = input("rejected", inProject)
	rejected["input"].(map[string]any)["commonSettings"].(map[string]any)["imageId"] = uuid.Must(uuid.NewV7()).String()
	require.Contains(t, query("user", create, rejected), "recipe_create_forbidden")
}
