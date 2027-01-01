package app_test

import (
	"encoding/json/v2"
	"net/http"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// tokenAuth authenticates the bearer token of each user of a test.
type tokenAuth map[string]requestctx.ActorUser

func (a tokenAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if u, ok := a[r.Header.Get("Authorization")]; ok {
		return u, nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

// The image and the default folder of a recipe are read with their own READ: the READ of the
// recipe gives neither. A purged image is told apart from an unreadable one.
func TestServerServesTheReferencesOfARecipe(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	auth := tokenAuth{}
	addUser := func(token string, role rbac.SystemRole, grants ...entity.Type) entity.UserID {
		id := seed.NewUser(t, pool, seed.User{Domain: domain})
		auth["Bearer "+token] = requestctx.ActorUser{ID: id, Role: role}
		var list []seed.Grant
		for _, on := range grants {
			list = append(list, seed.Grant{On: on, Perm: rbac.PermissionRead})
		}
		if list != nil {
			seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{id}, Grants: list})
		}
		return id
	}
	admin := addUser("admin", rbac.Superadmin)
	addUser("recipe", rbac.User, recipe.Type())
	addUser("image", rbac.User, recipe.Type(), entity.ImageKind{}.Type())
	addUser("folder", rbac.User, recipe.Type(), entity.VFolderKind{}.Type())

	insert := func(sql string, args ...any) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, pool.QueryRow(t.Context(), sql, args...).Scan(&id))
		return id
	}
	node := func(id entity.RuntimeID) {
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{project.Runtime()})
		}))
	}
	image := insert(`WITH r AS (INSERT INTO container_registries (registry_name, url, type)
			VALUES ('secret', 'https://secret.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'secret-image', 'registry.example.com', 'lib', 'secret-image', 'latest', n.id, 'x86_64', repeat('a', 72), 1,
			'COMPUTE', '{}'::json FROM n
		RETURNING id`)
	node(entity.NewID[entity.ImageKind](image).Runtime())
	folder := insert(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable,
			default_mount_permission, state)
		VALUES ('secret-folder', $1, '/mnt/data', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, project)
	node(entity.NewID[entity.VFolderKind](folder).Runtime())
	h100 := entity.NewID[devicemodelentity.Kind](insert(
		`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', 'H100', 80) RETURNING id`))

	base := startedServerAs(t, pool, auth)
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
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	settings := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindSession, []byte(raw))
		require.NoError(t, err)
		return s
	}
	destination := "/home/work/data"
	defaultFolder := recipe.NewReference(folder)
	made, err := store.Create(ctx, recipe.CreateInput{
		Name: "vllm", Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &project,
		Common: settings(`{"imageId":"` + image.String() + `","resources":[{"slotName":"cuda.device","quantity":"1"}]}`),
		Inputs: []recipe.Input{{
			Name: "data", Type: recipe.InputVFolder, DefaultVFolderID: &defaultFolder,
			Target: recipe.Target{MountDestination: &destination},
		}},
		Configurations: []recipe.Configuration{{
			Name: "h100", Order: 1, Settings: settings(`{"imageId":"` + image.String() + `"}`),
			Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{h100}},
		}},
	})
	require.NoError(t, err)

	const images = `images { path deleted image { entityId name } }`
	q := `{ recipe(id: "` + made.ID.String() + `") { name currentRevision { ` + images +
		` inputs { name defaultVfolder { entityId name } } configurations { name ` + images + ` } deviceSupports { status } } } }`
	read := func(token string) (map[string]any, string) {
		b, err := json.Marshal(map[string]any{"query": q})
		require.NoError(t, err)
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
		wantStatus(t, token, r, http.StatusOK)
		text, err := json.Marshal(r.body, json.Deterministic(true))
		require.NoError(t, err)
		require.Nil(t, r.body["errors"], string(text))
		data := r.body["data"].(map[string]any)["recipe"].(map[string]any)
		require.Equal(t, "vllm", data["name"])
		return data["currentRevision"].(map[string]any), string(text)
	}
	check := func(token string, deleted, seesImage, seesFolder bool) {
		revision, text := read(token)
		require.Len(t, revision["deviceSupports"], 1)
		configuration := revision["configurations"].([]any)[0].(map[string]any)
		for _, list := range []any{revision["images"], configuration["images"]} {
			require.Len(t, list, 1)
			got := list.([]any)[0].(map[string]any)
			require.Equal(t, "imageId", got["path"])
			require.Equal(t, deleted, got["deleted"], token)
			if seesImage {
				require.Equal(t, image.String(), got["image"].(map[string]any)["entityId"], token)
			} else {
				require.Nil(t, got["image"], token)
			}
		}
		input := revision["inputs"].([]any)[0].(map[string]any)
		require.Equal(t, "data", input["name"])
		if seesFolder {
			require.Equal(t, folder.String(), input["defaultVfolder"].(map[string]any)["entityId"], token)
		} else {
			require.Nil(t, input["defaultVfolder"], token)
		}
		if !seesImage {
			require.NotContains(t, text, image.String(), token)
			require.NotContains(t, text, "secret-image", token)
		}
		if !seesFolder {
			require.NotContains(t, text, folder.String(), token)
			require.NotContains(t, text, "secret-folder", token)
		}
	}
	check("recipe", false, false, false)
	check("image", false, true, false)
	check("folder", false, false, true)
	check("admin", false, true, true)

	_, err = pool.Exec(t.Context(), `DELETE FROM images WHERE id = $1`, image)
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), `DELETE FROM vfolders WHERE id = $1`, folder)
	require.NoError(t, err)
	check("admin", true, false, false)
	check("recipe", true, false, false)
}
