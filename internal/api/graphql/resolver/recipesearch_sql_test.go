package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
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
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	devicemodelstore "github.com/lablup/backend.ai/internal/store/api/devicemodel"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	vfolderstore "github.com/lablup/backend.ai/internal/store/api/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// A page of recipes that each name another image, default folder, scope, creator and device
// model is read with the statements a page of one project and one user recipe takes.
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

	projects, err := projectstore.New(projectstore.Deps{
		Pools: pools, Gate: gate, Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake,
	})
	require.NoError(t, err)
	users, err := userstore.New(userstore.Deps{
		Pools: pools, Gate: gate, Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake,
		Hasher: userstore.PBKDF2Hasher{},
	})
	require.NoError(t, err)
	models, err := devicemodelstore.New(devicemodelstore.Deps{
		Pools: pools, Gate: gate, Audit: audit.New(), Positions: writepos.New(), Graph: graph.New(),
	})
	require.NoError(t, err)

	domain := seed.NewDomain(t, pool, seed.Domain{})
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
	as := func(id entity.UserID) context.Context {
		u := requestctx.ActorUser{ID: id, Role: rbac.Superadmin}
		return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	}
	// The recipes of projects and of users take turns in the order of their names.
	var projectIDs, userIDs []string
	for i, name := range []string{"a", "b", "c", "d", "e", "f"} {
		project := seed.NewProject(t, pool, seed.Project{Domain: domain})
		creator := seed.NewUser(t, pool, seed.User{Domain: domain})
		image := images.Image(t, ns, name, `{}`)
		var folder entity.VFolderID
		require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO vfolders
			(name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			VALUES ($1, $2, '/mnt/data', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, name, project).Scan(&folder))
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			return graph.New().ProvisionIn(t.Context(), tx, folder.Runtime(), []entity.RuntimeID{project.Runtime()})
		}))
		var model devicemodelentity.DeviceModelID
		require.NoError(t, pool.QueryRow(t.Context(),
			`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`, name).Scan(&model))
		in := recipe.CreateInput{
			Name: name, Kind: recipe.KindSession,
			Common: settings(`{"imageId":"` + image.String() + `","resources":[{"slotName":"cuda.device","quantity":"1"}]}`),
			Inputs: []recipe.Input{{
				Name: "data", Type: recipe.InputVFolder, DefaultVFolderID: new(recipe.NewReference(folder.UUID())),
				Target: recipe.Target{MountDestination: new("/home/work/data")},
			}},
			Configurations: []recipe.Configuration{{Name: "gpu", Order: 1, Condition: recipe.DeviceCondition{
				Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{model},
			}}},
		}
		if i%2 == 0 {
			in.ScopeType, in.ProjectID = recipe.ScopeProject, &project
			projectIDs = append(projectIDs, project.String())
		} else {
			owner := seed.NewUser(t, pool, seed.User{Domain: domain})
			in.ScopeType, in.UserID = recipe.ScopeUser, &owner
			userIDs = append(userIDs, owner.String())
		}
		_, err := recipes.Create(as(creator), in)
		require.NoError(t, err)
	}

	res := &resolver.Resolver{}
	res.UseRecipes(recipes)
	res.UseImages(images.Store)
	res.UseVFolders(folders)
	res.UseProjects(projects)
	res.UseUsers(users)
	res.UseDeviceModels(models)
	res.Options.NodeWait = 200 * time.Millisecond
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	const q = `query($projects: [UUID!], $users: [UUID!], $limit: Int) {
		scopedRecipes(scope: {projectIds: $projects, userIds: $users}, orderBy: [{name: ASC}], limit: $limit) { totalCount items {
		project { entityId } user { entityId } creator { entityId }
		currentRevision { images { image { entityId } } inputs { defaultVfolder { entityId } }
		configurations { deviceCondition { deviceModels { entityId } } } } } } }`
	read := func(limit int) []string {
		body, err := json.Marshal(map[string]any{"query": q, "variables": map[string]any{"projects": projectIDs, "users": userIDs, "limit": limit}})
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		log.take()
		h.ServeHTTP(w, req)
		require.NotContains(t, w.Body.String(), `"errors"`)
		require.Equal(t, 5*limit, strings.Count(w.Body.String(), `"entityId"`), w.Body.String())
		require.Contains(t, w.Body.String(), `"totalCount":6`)
		return log.take()
	}
	// The project, user and device model nodes are read one statement each, as every search
	// that selects them reads them today. Their statements are left out of the comparison, as
	// are savepoint and release savepoint, which sqlLog does not keep.
	ofRecipes := func(statements []string) []string {
		return slices.DeleteFunc(statements, func(q string) bool {
			head, _, _ := strings.Cut(q, "\n")
			return head == "-- name: GetProject :one" || head == "-- name: GetUser :one" || head == "-- name: GetDeviceModel :one"
		})
	}
	two, six := ofRecipes(read(2)), ofRecipes(read(6))
	require.Len(t, six, len(two), strings.Join(six, "\n"))
}
