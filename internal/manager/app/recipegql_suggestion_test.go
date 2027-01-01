package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	devicemodelstore "github.com/lablup/backend.ai/internal/store/api/devicemodel"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// The resource groups, configurations and device models of suggestions are objects, and more
// combinations of them take no more statements.
func TestRecipeSuggestionObjectsTakeAFixedNumberOfStatements(t *testing.T) {
	t.Parallel()
	log := &sqlLog{}
	config := migrationtest.New(t).Config()
	config.ConnConfig.Tracer = log
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	images := imagestoretest.New(t, pool)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	pools, gate := db.NewPools(pool, nil, nil, ""), rbacstore.NewGate(rbacstore.NewReader(), singletons)
	recipes, err := recipestore.New(recipestore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)
	groups, err := resourcegroupstore.New(resourcegroupstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)
	models, err := devicemodelstore.New(devicemodelstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
	})
	require.NoError(t, err)

	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.Join(t, pool, seed.Membership{Project: project, User: admin})
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))

	exec := func(sql string, args ...any) {
		_, err := pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	scan := func(sql string, args ...any) (id uuid.UUID) {
		require.NoError(t, pool.QueryRow(t.Context(), sql, args...).Scan(&id))
		return id
	}
	const memory = int64(80) << 30
	// cluster is a resource group with one agent of one device of a new device model.
	cluster := func(name string) devicemodelentity.DeviceModelID {
		var model devicemodelentity.DeviceModelID
		require.NoError(t, pool.QueryRow(t.Context(),
			`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, $2) RETURNING id`, name, memory).Scan(&model))
		group := scan(`WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id)
			INSERT INTO resource_groups (name, is_public, scheduling_profile_id) SELECT $1, false, p.id FROM p RETURNING id`, name)
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			node := entity.NewID[entity.ResourceGroupKind](group).Runtime()
			return graph.New().ProvisionIn(t.Context(), tx, node, nil)
		}))
		exec(`INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2)`, project, group)
		exec(`INSERT INTO domain_resource_group_relations (domain_id, resource_group_id) VALUES ($1, $2)`, domain, group)
		agent := scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ($1, $2, '1', 'x86_64') RETURNING id`, name, group)
		exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('node', $1::uuid::text, 'agent', $1::uuid, 'alive', now(), '{}')`, agent)
		exec(`INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
			VALUES ($1, $2, 'gpu.nvidia.com', 'p', $3, $4, true)`, agent, model.UUID(), name, memory)
		exec(`INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity)
			SELECT $1, id, CASE slot_name WHEN 'cpu' THEN 8 ELSE $2::bigint END
			FROM resource_slot_types WHERE slot_name IN ('cpu', 'mem', 'cuda.mem')`, agent, memory)
		return model
	}
	image := images.Image(t, images.Namespace(t, "reg"), "img", `{}`)
	settings, err := recipe.Parse(recipe.KindSession, []byte(`{"imageId":"`+image.String()+`","resources":[
		{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"},{"slotName":"cuda.device","quantity":"1"}]}`))
	require.NoError(t, err)
	create := func(name string, configurations int) uuid.UUID {
		in := recipe.CreateInput{Name: name, Kind: recipe.KindSession, ScopeType: recipe.ScopePublic, Common: settings}
		for i := range configurations {
			in.Configurations = append(in.Configurations, recipe.Configuration{
				Name: name + string(rune('a'+i)), Order: int32(i),
				Condition: recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "1g"}},
			})
		}
		made, err := recipes.Create(ctx, in)
		require.NoError(t, err)
		return made.ID.UUID()
	}

	res := &resolver.Resolver{}
	res.UseRecipes(recipes)
	res.UseImages(images.Store)
	res.UseDeviceModels(models)
	res.UseResourceGroups(resourcegroupapi.Stores{ResourceGroups: groups})
	res.Options.NodeWait = 200 * time.Millisecond
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	const q = `query($in: RecipeSuggestionsInput!) { recipeSuggestions(input: $in) {
		revision { revisionNumber }
		suggestions { resourceGroup { name } configuration { name } deviceModel { displayName } }
		exclusions { resourceGroup { name } configuration { name } deviceModel { displayName } } } }`
	read := func(id uuid.UUID, combinations int) []string {
		body, err := json.Marshal(map[string]any{"query": q, "variables": map[string]any{"in": map[string]any{
			"recipeId": id, "projectId": project.UUID(),
		}}})
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		log.take()
		h.ServeHTTP(w, req)
		require.NotContains(t, w.Body.String(), `"errors"`)
		// Every suggestion and exclusion names its three objects.
		require.NotContains(t, w.Body.String(), `:null`)
		require.Equal(t, combinations, strings.Count(w.Body.String(), `"resourceGroup"`), w.Body.String())
		return log.take()
	}

	first := cluster("g0")
	cluster("g1")
	cluster("g2")
	// The groups and models are the same, so the combinations alone grow. A generic
	// configuration goes on every one of them.
	one := read(create("one", 1), 3)
	three := read(create("three", 3), 9)
	require.Len(t, three, len(one), strings.Join(three, "\n"))

	// A named configuration is excluded from the devices it does not name.
	named, err := recipes.Create(ctx, recipe.CreateInput{
		Name: "named", Kind: recipe.KindSession, ScopeType: recipe.ScopePublic, Common: settings,
		Configurations: []recipe.Configuration{{
			Name: "g0", Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{first}},
		}},
	})
	require.NoError(t, err)
	// The default group is told first, though its name sorts last.
	last := scan(`UPDATE resource_groups SET is_default = true WHERE name = 'g2' RETURNING id`)
	compareSuggestionAPIs(ctx, t, h, suggestionWorld{
		recipes: recipes, recipe: named.ID.UUID(), project: project, first: last,
		outsider: seed.NewUser(t, pool, seed.User{Domain: domain}),
	})
}

// suggestionWorld is what the comparison of the two APIs asks about.
type suggestionWorld struct {
	recipes  recipeapi.Ops
	recipe   uuid.UUID
	project  entity.ProjectID
	outsider entity.UserID
	// first is the resource group of the first exclusion.
	first uuid.UUID
}
