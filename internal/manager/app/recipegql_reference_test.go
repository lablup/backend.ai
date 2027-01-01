package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// sqlLog keeps the statements of a pool, without the savepoint the pipeline opens around
// each item of a bulk read.
type sqlLog struct {
	mu   sync.Mutex
	list []string
}

func (l *sqlLog) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !strings.HasPrefix(d.SQL, "savepoint ") && !strings.HasPrefix(d.SQL, "release savepoint ") {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.list = append(l.list, d.SQL)
	}
	return ctx
}

func (*sqlLog) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (l *sqlLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.list
	l.list = nil
	return out
}

// Recipes that each name other images are read with the statements one recipe takes.
func TestRecipeImagesTakeAFixedNumberOfStatements(t *testing.T) {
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
	recipes, err := recipestore.New(recipestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)

	admin := seed.NewUser(t, pool, seed.User{Domain: seed.NewDomain(t, pool, seed.Domain{})})
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))

	var h100 devicemodelentity.DeviceModelID
	require.NoError(t, pool.QueryRow(t.Context(),
		`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', 'H100', 80) RETURNING id`).Scan(&h100))
	ns := images.Namespace(t, "reg")
	settings := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindSession, []byte(raw))
		require.NoError(t, err)
		return s
	}
	var ids []string
	for _, name := range []string{"a", "b", "c"} {
		common, own := images.Image(t, ns, name+"-common", `{}`), images.Image(t, ns, name+"-own", `{}`)
		made, err := recipes.Create(ctx, recipe.CreateInput{
			Name: name, Kind: recipe.KindSession, ScopeType: recipe.ScopePublic,
			Common: settings(`{"imageId":"` + common.String() + `","resources":[{"slotName":"cuda.device","quantity":"1"}]}`),
			Configurations: []recipe.Configuration{{
				Name: "h100", Order: 1, Settings: settings(`{"imageId":"` + own.String() + `"}`),
				Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{h100}},
			}},
		})
		require.NoError(t, err)
		ids = append(ids, compat.EncodeID("Recipe", made.ID))
	}

	res := &resolver.Resolver{}
	res.UseRecipes(recipes)
	res.UseImages(images.Store)
	res.Options.NodeWait = 200 * time.Millisecond
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	const q = `query($ids: [ID!]!) { nodes(ids: $ids) { ... on Recipe { currentRevision {
		images { image { entityId } } configurations { images { image { entityId } } } } } } }`
	read := func(ids []string) []string {
		body, err := json.Marshal(map[string]any{"query": q, "variables": map[string]any{"ids": ids}})
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		log.take()
		h.ServeHTTP(w, req)
		require.NotContains(t, w.Body.String(), `"errors"`)
		require.Equal(t, 2*len(ids), strings.Count(w.Body.String(), `"entityId"`), w.Body.String())
		return log.take()
	}
	one, three := read(ids[:1]), read(ids)
	require.Len(t, three, len(one), strings.Join(three, "\n"))
}
