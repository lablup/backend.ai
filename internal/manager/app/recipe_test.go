package app_test

import (
	"encoding/json/v2"
	"net/http"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/api/audit"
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
	pool := dbtest.New(t)
	base := startedServerOn(t, pool)

	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	store, err := recipestore.New(recipestore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake,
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
