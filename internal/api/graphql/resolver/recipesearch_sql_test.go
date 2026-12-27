package resolver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	vfolderstore "github.com/lablup/backend.ai/internal/store/api/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// A page of recipes that each name another image and default folder is read with the
// statements a page of one takes.
func TestRecipeSearchTakesAFixedNumberOfStatements(t *testing.T) {
	log := &sqlLog{}
	config := dbtest.New(t).Config()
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
		Pools: pools, Gate: gate, Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake,
	})
	require.NoError(t, err)
	folders, err := vfolderstore.New(vfolderstore.Deps{
		Pools: pools, Gate: gate, Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake,
	})
	require.NoError(t, err)

	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))

	ns := images.Namespace(t, "reg")
	settings := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindSession, []byte(raw))
		require.NoError(t, err)
		return s
	}
	for _, name := range []string{"a", "b", "c"} {
		image := images.Image(t, ns, name, `{}`)
		var folder entity.VFolderID
		require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO vfolders
			(name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			VALUES ($1, $2, '/mnt/data', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, name, project).Scan(&folder))
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			return graph.New().ProvisionIn(t.Context(), tx, folder.Runtime(), []entity.RuntimeID{project.Runtime()})
		}))
		_, err := recipes.Create(ctx, recipe.CreateInput{
			Name: name, Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &project,
			Common: settings(`{"imageId":"` + image.String() + `"}`),
			Inputs: []recipe.Input{{
				Name: "data", Type: recipe.InputVFolder, DefaultVFolderID: new(recipe.NewReference(folder.UUID())),
				Target: recipe.Target{MountDestination: new("/home/work/data")},
			}},
			Configurations: []recipe.Configuration{{Name: "cpu", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}}},
		})
		require.NoError(t, err)
	}

	res := &resolver.Resolver{}
	res.UseRecipes(recipes)
	res.UseImages(images.Store)
	res.UseVFolders(folders)
	res.Options.NodeWait = 200 * time.Millisecond
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	const q = `query($id: [UUID!]!, $limit: Int) { scopedRecipes(scope: {projectIds: $id}, limit: $limit) { totalCount items { currentRevision {
		images { image { entityId } } configurations { name } inputs { defaultVfolder { entityId } } } } } }`
	read := func(limit int) []string {
		body, err := json.Marshal(map[string]any{"query": q, "variables": map[string]any{"id": []string{project.String()}, "limit": limit}})
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		log.take()
		h.ServeHTTP(w, req)
		require.NotContains(t, w.Body.String(), `"errors"`)
		require.Equal(t, 2*limit, strings.Count(w.Body.String(), `"entityId"`), w.Body.String())
		require.Contains(t, w.Body.String(), `"totalCount":3`)
		return log.take()
	}
	one, three := read(1), read(3)
	require.Len(t, three, len(one), strings.Join(three, "\n"))
}
