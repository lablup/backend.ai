package recipestore_test

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

type recorder struct{}

func (recorder) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// statements counts the statements that read a recipe table.
type statements struct {
	n     atomic.Int64
	total atomic.Int64
	// deadlocks counts the statements a deadlock ended, which a write runs again.
	deadlocks atomic.Int32
}

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.total.Add(1)
	if strings.Contains(d.SQL, "FROM recipe") {
		s.n.Add(1)
	}
	return ctx
}

func (s *statements) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	var failed *pgconn.PgError
	if errors.As(d.Err, &failed) && failed.Code == "40P01" {
		s.deadlocks.Add(1)
	}
}

type env struct {
	pool       *pgxpool.Pool
	store      *recipestore.Store
	statements *statements
	project    entity.ProjectID
	domain     entity.DomainID
	// user is a regular user with the READ of the images and folders of the project.
	user     entity.UserID
	admin    context.Context
	member   context.Context
	outsider context.Context
	image    uuid.UUID
	other    uuid.UUID
	vfolder  uuid.UUID
	h100     devicemodelentity.DeviceModelID
	a100     devicemodelentity.DeviceModelID
}

func actor(id entity.UserID, role rbac.SystemRole) context.Context {
	c := requestctx.WithRequestID(context.Background(), "request-1")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, recipestore.Options{})
}

func newEnvWith(t *testing.T, options recipestore.Options) *env {
	t.Helper()
	e := &env{statements: &statements{}}
	config := dbtest.New(t).Config()
	config.ConnConfig.Tracer = e.statements
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	e.pool = pool
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	e.store, err = recipestore.New(recipestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
		Options:  options,
	})
	require.NoError(t, err)

	seed.NewCudaMemSlot(t, pool)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	e.domain = domain
	e.project = seed.NewProject(t, pool, seed.Project{Domain: domain})
	e.user = seed.NewUser(t, pool, seed.User{Domain: domain})
	e.member = actor(e.user, rbac.User)
	outsider := seed.NewUser(t, pool, seed.User{Domain: domain})
	e.outsider = actor(outsider, rbac.User)
	e.admin = actor(seed.NewUser(t, pool, seed.User{Domain: domain}), rbac.Superadmin)
	seed.NewRole(t, pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
	}})

	// The roles the presets make: the owner of a user scope and a member of the public scope.
	seed.NewRole(t, pool, seed.Role{Scope: e.user.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: recipe.Type(), Perm: rbac.PermissionCreate},
	}})
	seed.NewRole(t, pool, seed.Role{Scope: singletons.Public, Users: []entity.UserID{e.user, outsider}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})

	e.image, e.other = e.addImage(t, e.project), e.addImage(t, e.project)
	e.vfolder = e.scan(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('data', $1, '/mnt/data', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, e.project)
	e.node(t, entity.NewID[entity.VFolderKind](e.vfolder).Runtime(), e.project)
	model := `INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`
	e.h100 = entity.NewID[devicemodelentity.Kind](e.scan(t, model, "H100"))
	e.a100 = entity.NewID[devicemodelentity.Kind](e.scan(t, model, "A100"))
	return e
}

func (e *env) scan(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.pool.QueryRow(t.Context(), sql, args...).Scan(&id))
	return id
}

// node puts the entity in the project.
func (e *env) node(t *testing.T, id entity.RuntimeID, project entity.ProjectID) {
	t.Helper()
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{project.Runtime()})
	}))
}

func (e *env) addImage(t *testing.T, project entity.ProjectID) uuid.UUID {
	t.Helper()
	name := "img-" + uuid.Must(uuid.NewV7()).String()
	id := e.scan(t, `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT $1, 'registry.example.com', 'lib', $1, 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n
		RETURNING id`, name, "https://"+name+".example.com")
	e.node(t, entity.NewID[entity.ImageKind](id).Runtime(), project)
	return id
}

func ptr[T any](v T) *T { return &v }

func settings(t *testing.T, raw string) recipe.Settings {
	t.Helper()
	s, err := recipe.Parse(recipe.KindSession, []byte(raw))
	require.NoError(t, err)
	return s
}

func common(t *testing.T, image uuid.UUID) recipe.Settings {
	t.Helper()
	return settings(t, `{"imageId":"`+image.String()+`","resources":[`+slots("1")+`]}`)
}

// slots are the resources of a kernel: the required slots and the GPU devices.
func slots(devices string) string {
	return `{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"},{"slotName":"cuda.device","quantity":"` +
		devices + `"}`
}

// memorySlots are the slots of a GPU request a deployment takes.
func memorySlots() string {
	return `{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"},{"slotName":"cuda.mem","quantity":"1073741824"}`
}

func named(id devicemodelentity.DeviceModelID) recipe.DeviceCondition {
	return recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{id}}
}

// input is a personal recipe with a configuration for H100 and one for A100.
func (e *env) input(t *testing.T, name string) recipe.CreateInput {
	t.Helper()
	return recipe.CreateInput{
		Name: name, Kind: recipe.KindSession, ScopeType: recipe.ScopeUser, Common: common(t, e.image),
		Inputs: []recipe.Input{{
			Name: "data", Type: recipe.InputVFolder, DefaultVFolderID: ptr(recipe.NewReference(e.vfolder)),
			Target: recipe.Target{MountDestination: ptr("/home/work/data")},
		}},
		Configurations: []recipe.Configuration{
			{Name: "h100", Order: 1, Settings: settings(t, `{"tag":"fp8"}`), Condition: named(e.h100)},
			{Name: "a100", Order: 2, Settings: settings(t, `{"imageId":"`+e.other.String()+`"}`), Condition: named(e.a100)},
		},
	}
}

func (e *env) recipes(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM recipes`).Scan(&n))
	return n
}

func TestCreateThenGetReturnsTheFirstRevision(t *testing.T) {
	e := newEnv(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	got, err := e.store.Get(e.member, made.ID)
	require.NoError(t, err)
	require.Equal(t, made, got)

	require.Equal(t, e.user, *got.UserID)
	require.Equal(t, int32(1), got.Revision.Number)
	require.Len(t, got.Revision.Configurations, 2)
	require.Equal(t, "h100", got.Revision.Configurations[0].Name)
	require.Equal(t, "a100", got.Revision.Configurations[1].Name)
	require.Equal(t, named(e.a100), got.Revision.Configurations[1].Condition)
	require.Len(t, got.Revision.Supports, 2)
	for _, s := range got.Revision.Supports {
		require.Equal(t, recipe.StatusUnverified, s.Status)
	}
	require.Equal(t, recipe.NewReference(e.image), *got.Revision.Common.(*recipe.SessionSettings).ImageID)
	require.Equal(t, recipe.NewReference(e.vfolder), *got.Revision.Inputs[0].DefaultVFolderID)

	var stored string
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT v.common_settings::text || v.inputs::text || string_agg(c.settings::text, '')
		FROM recipe_revisions v JOIN recipe_configurations c ON c.revision_id = v.id GROUP BY v.id`).Scan(&stored))
	for _, id := range []uuid.UUID{e.image, e.other, e.vfolder, e.h100.UUID()} {
		require.NotContains(t, stored, id.String())
	}
}

// A deleted image is told apart from one left out; a deleted folder leaves no default.
func TestReadAfterTheReferencesAreDeleted(t *testing.T) {
	e := newEnv(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	for table, id := range map[string]uuid.UUID{"images": e.image, "vfolders": e.vfolder, "device_models": e.h100.UUID()} {
		_, err := e.pool.Exec(t.Context(), `DELETE FROM `+table+` WHERE id = $1`, id)
		require.NoError(t, err)
	}
	got, err := e.store.Get(e.member, made.ID)
	require.NoError(t, err)
	require.Equal(t, recipe.DeletedReference(), *got.Revision.Common.(*recipe.SessionSettings).ImageID)
	require.Nil(t, got.Revision.Configurations[0].Settings.(*recipe.SessionSettings).ImageID)
	require.Nil(t, got.Revision.Inputs[0].DefaultVFolderID)
	require.Empty(t, got.Revision.Configurations[0].Condition.DeviceModelIDs)
}

func TestCPUAndUnsupportedSupports(t *testing.T) {
	e := newEnv(t)
	in := recipe.CreateInput{
		Name: "cpu", Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &e.project,
		Common:         settings(t, `{}`),
		Configurations: []recipe.Configuration{{Name: "cpu", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}}},
		Unsupported:    []recipe.UnsupportedDevice{{DeviceModelID: e.h100, Reason: "too old"}},
	}
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	require.Len(t, made.Revision.Supports, 2)
	for _, s := range made.Revision.Supports {
		if s.ConfigurationID == nil {
			require.Equal(t, recipe.StatusUnsupported, s.Status)
			require.Equal(t, "too old", *s.Reason)
		} else {
			require.Nil(t, s.DeviceModelID)
		}
	}
	_, err = e.store.Create(e.admin, in)
	require.ErrorIs(t, err, errcode.Conflict, "a name is one in its scope")
}

func TestPermissions(t *testing.T) {
	e := newEnv(t)
	public := e.input(t, "public")
	public.ScopeType, public.Inputs = recipe.ScopePublic, nil
	_, err := e.store.Create(e.member, public)
	require.ErrorIs(t, err, errcode.Forbidden)
	made, err := e.store.Create(e.admin, public)
	require.NoError(t, err)
	_, err = e.store.Get(e.outsider, made.ID)
	require.NoError(t, err, "a public recipe is read by every user")

	personal, err := e.store.Create(e.member, e.input(t, "personal"))
	require.NoError(t, err)
	_, err = e.store.Get(e.outsider, personal.ID)
	require.ErrorIs(t, err, errcode.Forbidden)
	res, err := e.store.BulkGet(e.outsider, []recipeentity.RecipeID{made.ID, personal.ID})
	require.NoError(t, err)
	require.Len(t, res.Successes, 1)
	require.Len(t, res.Failed, 1)
}

func TestReferencesNeedReadAndSaveNothing(t *testing.T) {
	e := newEnv(t)
	refusal := func(err error) string {
		t.Helper()
		require.ErrorIs(t, err, errcode.Forbidden)
		var coded *errcode.Error
		require.True(t, errors.As(err, &coded))
		return coded.Error()
	}
	// The member has no role in the other project, so it reads nothing of it.
	other := seed.NewProject(t, e.pool, seed.Project{Domain: e.domain})
	hidden := e.addImage(t, other)
	folder := e.scan(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('hidden', $1, '/mnt/hidden', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, other)
	e.node(t, entity.NewID[entity.VFolderKind](folder).Runtime(), other)

	var refusals []string
	for _, image := range []uuid.UUID{hidden, uuid.Must(uuid.NewV7())} {
		in := e.input(t, "image")
		in.Common = common(t, image)
		_, err := e.store.Create(e.member, in)
		refusals = append(refusals, refusal(err))
	}
	for _, id := range []uuid.UUID{folder, uuid.Must(uuid.NewV7())} {
		in := e.input(t, "folder")
		in.Inputs[0].DefaultVFolderID = ptr(recipe.NewReference(id))
		_, err := e.store.Create(e.member, in)
		refusals = append(refusals, refusal(err))
	}
	for _, r := range refusals[1:] {
		require.Equal(t, refusals[0], r)
	}
	require.Zero(t, e.recipes(t))

	in := e.input(t, "admin")
	in.Common = common(t, uuid.Must(uuid.NewV7()))
	_, err := e.store.Create(e.admin, in)
	require.ErrorIs(t, err, errcode.InvalidInput, "a superadmin passes the gate and the foreign key refuses")
	require.Zero(t, e.recipes(t))
}

func TestBulkGetReadsWithAFixedNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	var ids []recipeentity.RecipeID
	for _, name := range []string{"a", "b", "c"} {
		made, err := e.store.Create(e.member, e.input(t, name))
		require.NoError(t, err)
		ids = append(ids, made.ID)
	}
	count := func(ids []recipeentity.RecipeID) int64 {
		e.statements.n.Store(0)
		res, err := e.store.BulkGet(e.member, ids)
		require.NoError(t, err)
		require.Len(t, res.Successes, len(ids))
		return e.statements.n.Load()
	}
	one := count(ids[:1])
	require.Positive(t, one)
	require.Equal(t, one, count(ids))
}

// variant is a runtime variant and two of its presets, in the order of their ids.
func (e *env) variant(t *testing.T) (uuid.UUID, [2]uuid.UUID) {
	t.Helper()
	variant := e.scan(t, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ('vllm', '{}') RETURNING id`)
	insert := `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES ($1, $2, 1, 'env', 'str', $2) RETURNING id`
	return variant, [2]uuid.UUID{e.scan(t, insert, variant, "MODE"), e.scan(t, insert, variant, "LIMIT")}
}

// modelInput is a model deployment recipe of the project that names the presets in the order
// given, with a generic configuration.
func modelInput(t *testing.T, e *env, variant uuid.UUID, presets [2]uuid.UUID) recipe.CreateInput {
	t.Helper()
	model := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindModelDeployment, []byte(raw))
		require.NoError(t, err)
		return s
	}
	return recipe.CreateInput{
		Name: "model", Kind: recipe.KindModelDeployment, ScopeType: recipe.ScopeProject, ProjectID: &e.project,
		Common: model(`{"strategy":"rolling","strategySettings":{"max_unavailable":{"count":10},"max_surge":{"count":1}},
			"initialRevision":{"runtimeVariantId":"` + variant.String() + `","environ":{"AB":"1","C":"2"},
			"presetValues":[{"runtimeVariantPresetId":"` + presets[0].String() + `","value":"fast"},
				{"runtimeVariantPresetId":"` + presets[1].String() + `","value":"10"}],
			"modelDefinition":{"models":[{"name":"m","model_path":"/models"}],"big":1e21,"zero":-0}}}`),
		Configurations: []recipe.Configuration{{Name: "any", Order: 1, Settings: model(`{"initialRevision":{"environ":{"LONG_NAME":"1","Z":"2"},
			"resourceSlots":[{"slotName":"cuda.mem","quantity":"1"}]}}`),
			Condition: recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "16g"}}}},
	}
}

func equal(t *testing.T, want, got recipe.Settings) {
	t.Helper()
	same, err := recipe.Equal(want, got)
	require.NoError(t, err)
	require.True(t, same, "%+v differs from %+v", got, want)
}

func TestModelDeploymentReadsAsSaved(t *testing.T) {
	e := newEnv(t)
	variant, presets := e.variant(t)
	in := modelInput(t, e, variant, presets)
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	got, err := e.store.Get(e.admin, made.ID)
	require.NoError(t, err)
	equal(t, in.Common, got.Revision.Common)
	require.Len(t, got.Revision.Configurations, 1)
	equal(t, in.Configurations[0].Settings, got.Revision.Configurations[0].Settings)
	require.Equal(t, recipe.ConditionGeneric, got.Revision.Configurations[0].Condition.Type)
	require.Equal(t, "17179869184", got.Revision.Configurations[0].Condition.MinMemory.Expr)
	require.Empty(t, got.Revision.Supports)
}

func TestARowThatDoesNotExistIsNamedByItsItem(t *testing.T) {
	e := newEnv(t)
	variant, presets := e.variant(t)
	missing := uuid.Must(uuid.NewV7())
	for _, c := range []struct {
		want  string
		input func() recipe.CreateInput
	}{
		{"common: imageId does not exist", func() recipe.CreateInput {
			in := e.input(t, "image")
			in.Common = common(t, missing)
			return in
		}},
		// The id of a row of another table is not that of an image.
		{"common: imageId does not exist", func() recipe.CreateInput {
			in := e.input(t, "other table")
			in.Common = common(t, e.h100.UUID())
			return in
		}},
		{"configurations.a100: imageId does not exist", func() recipe.CreateInput {
			in := e.input(t, "override")
			in.Configurations[1].Settings = settings(t, `{"imageId":"`+missing.String()+`"}`)
			return in
		}},
		{"inputs.data.defaultVfolderId does not exist", func() recipe.CreateInput {
			in := e.input(t, "folder")
			in.Inputs[0].DefaultVFolderID = ptr(recipe.NewReference(missing))
			return in
		}},
		{"common: initialRevision.presetValues.1.runtimeVariantPresetId does not exist", func() recipe.CreateInput {
			return modelInput(t, e, variant, [2]uuid.UUID{presets[0], missing})
		}},
		{"configurations.h100: a device model does not exist", func() recipe.CreateInput {
			in := e.input(t, "model")
			in.Configurations[0].Condition = named(entity.NewID[devicemodelentity.Kind](missing))
			return in
		}},
		{"unsupported.0: the device model does not exist", func() recipe.CreateInput {
			in := e.input(t, "unsupported")
			in.Unsupported = []recipe.UnsupportedDevice{{DeviceModelID: entity.NewID[devicemodelentity.Kind](missing), Reason: "old"}}
			return in
		}},
	} {
		_, err := e.store.Create(e.admin, c.input())
		require.ErrorIs(t, err, errcode.InvalidInput, c.want)
		require.ErrorContains(t, err, c.want)
	}
	require.Zero(t, e.recipes(t))
}

func TestAScopeThatIsNotReadyTakesNoRecipe(t *testing.T) {
	e := newEnv(t)
	for table, id := range map[string]uuid.UUID{"projects": e.project.UUID(), "users": e.user.UUID()} {
		_, err := e.pool.Exec(t.Context(), `UPDATE `+table+` SET state = 'deleted', deleted_at = now() WHERE id = $1`, id)
		require.NoError(t, err)
	}
	personal := e.input(t, "personal")
	personal.UserID = &e.user
	project := e.input(t, "project")
	project.ScopeType, project.ProjectID = recipe.ScopeProject, &e.project
	for _, in := range []recipe.CreateInput{personal, project} {
		_, err := e.store.Create(e.admin, in)
		require.ErrorIs(t, err, errcode.Conflict, in.Name)
	}
	require.Zero(t, e.recipes(t))
}

// locking is a create that names two rows, the one of the higher id first.
type locking struct {
	in        recipe.CreateInput
	low, high uuid.UUID
}

// A write that locks several rows takes them in the order of their ids, as a merge of device
// models does. A create that names them in the other order waits for the first without
// holding the second.
func TestCreateLocksTheRowsItRefersToInTheOrderOfTheirIDs(t *testing.T) {
	ordered := func(a, b uuid.UUID) locking {
		if bytes.Compare(a[:], b[:]) > 0 {
			return locking{low: b, high: a}
		}
		return locking{low: a, high: b}
	}
	cases := map[string]func(t *testing.T, e *env) locking{
		"device_models": func(t *testing.T, e *env) locking {
			out := ordered(e.h100.UUID(), e.a100.UUID())
			in := e.input(t, "devices")
			slices.Reverse(in.Configurations)
			in.Configurations[0].Condition = named(entity.NewID[devicemodelentity.Kind](out.high))
			in.Configurations[1].Condition = named(entity.NewID[devicemodelentity.Kind](out.low))
			out.in = in
			return out
		},
		"images": func(t *testing.T, e *env) locking {
			out := ordered(e.image, e.other)
			in := e.input(t, "images")
			in.Common = common(t, out.high)
			in.Configurations[0].Settings = settings(t, `{"imageId":"`+out.low.String()+`"}`)
			in.Configurations[1].Settings = nil
			out.in = in
			return out
		},
		"runtime_variant_presets": func(t *testing.T, e *env) locking {
			variant, presets := e.variant(t)
			out := ordered(presets[0], presets[1])
			out.in = modelInput(t, e, variant, [2]uuid.UUID{out.high, out.low})
			return out
		},
	}
	for table, arrange := range cases {
		t.Run(table, func(t *testing.T) {
			e := newEnv(t)
			c := arrange(t, e)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			blocker, err := e.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = blocker.Rollback(context.WithoutCancel(ctx)) }()
			lock := `SELECT id FROM ` + table + ` WHERE id = $1 FOR UPDATE`
			_, err = blocker.Exec(ctx, lock, c.low)
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() {
				_, err := e.store.Create(e.admin, c.in)
				done <- err
			}()
			e.waiting(ctx, t)
			_, err = blocker.Exec(ctx, lock+` NOWAIT`, c.high)
			require.NoError(t, err, "the create holds the row of the higher id")
			require.NoError(t, blocker.Commit(ctx))
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-ctx.Done():
				t.Fatal("the create did not end")
			}
		})
	}
}

func TestCreateRecordsTheFirstState(t *testing.T) {
	e := newEnv(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	var rows int
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_id = $1`,
		made.ID).Scan(&rows))
	require.Equal(t, 1, rows)
	var target, category, state, actorType string
	var actorID uuid.UUID
	var from *string
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT target_type, category, from_state, to_state, actor_type, actor_id
		FROM transition_history WHERE target_id = $1`, made.ID).Scan(&target, &category, &from, &state, &actorType, &actorID))
	require.Equal(t, []string{"recipe", "state", "ready", "user"}, []string{target, category, state, actorType})
	require.Nil(t, from)
	require.Equal(t, e.user.UUID(), actorID)
}

// waiting waits until a statement of the database waits for a lock.
func (e *env) waiting(ctx context.Context, t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 20*time.Millisecond)
}

// A soft delete of the scope and a create take turns: the create reads the state the soft
// delete committed, and the soft delete waits for a create that read the scope as ready.
func TestCreateAndTheSoftDeleteOfItsScopeTakeTurns(t *testing.T) {
	for table, scope := range map[string]recipe.ScopeType{"projects": recipe.ScopeProject, "users": recipe.ScopeUser} {
		t.Run(table, func(t *testing.T) {
			e := newEnv(t)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			in := e.input(t, "raced")
			in.ScopeType = scope
			id := e.user.UUID()
			if scope == recipe.ScopeProject {
				in.ProjectID, id = &e.project, e.project.UUID()
			} else {
				in.UserID = &e.user
			}
			softDelete := `UPDATE ` + table + ` SET state = 'deleted', deleted_at = now() WHERE id = $1`
			done := make(chan error, 1)
			create := func() {
				go func() {
					_, err := e.store.Create(e.admin, in)
					done <- err
				}()
				e.waiting(ctx, t)
			}
			result := func() error {
				select {
				case err := <-done:
					return err
				case <-ctx.Done():
					t.Fatal("the create did not end")
					return nil
				}
			}

			// The create holds the scope while it waits for a device model.
			blocker, err := e.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = blocker.Rollback(context.WithoutCancel(ctx)) }()
			_, err = blocker.Exec(ctx, `SELECT id FROM device_models WHERE id = $1 FOR UPDATE`, e.h100)
			require.NoError(t, err)
			create()
			_, err = e.pool.Exec(ctx, `SELECT id FROM `+table+` WHERE id = $1 FOR NO KEY UPDATE NOWAIT`, id)
			require.Error(t, err, "a soft delete would not wait for the create")
			require.NoError(t, blocker.Commit(ctx))
			require.NoError(t, result())

			// The soft delete is not yet committed when the create reads the scope.
			deletion, err := e.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = deletion.Rollback(context.WithoutCancel(ctx)) }()
			_, err = deletion.Exec(ctx, softDelete, id)
			require.NoError(t, err)
			in.Name = "late"
			create()
			require.NoError(t, deletion.Commit(ctx))
			require.ErrorIs(t, result(), errcode.Conflict)
			require.Equal(t, 1, e.recipes(t))
		})
	}
}

// A purge of a user locks the user and then writes its personal project. A create of that
// user waits for it before it holds the project.
func TestCreateHoldsItsCreatorBeforeItsScope(t *testing.T) {
	e := newEnv(t)
	acting, ok := requestctx.ActingUser(e.admin)
	require.True(t, ok)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	purge, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = purge.Rollback(context.WithoutCancel(ctx)) }()
	_, err = purge.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, acting.ID)
	require.NoError(t, err)

	in := e.input(t, "purged")
	in.ScopeType, in.ProjectID = recipe.ScopeProject, &e.project
	done := make(chan error, 1)
	go func() {
		_, err := e.store.Create(e.admin, in)
		done <- err
	}()
	e.waiting(ctx, t)
	_, err = purge.Exec(ctx, `SELECT id FROM projects WHERE id = $1 FOR NO KEY UPDATE NOWAIT`, e.project)
	require.NoError(t, err, "the create holds the project")
	require.NoError(t, purge.Commit(ctx))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("the create did not end")
	}
}

func TestAProjectRecipeIsReadWithItsProjectRole(t *testing.T) {
	e := newEnv(t)
	in := e.input(t, "shared")
	in.ScopeType, in.ProjectID = recipe.ScopeProject, &e.project
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	_, err = e.store.Get(e.member, made.ID)
	require.NoError(t, err)

	_, refused := e.store.Get(e.outsider, made.ID)
	require.ErrorIs(t, refused, errcode.Forbidden)
	_, missing := e.store.Get(e.outsider, entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7())))
	require.EqualError(t, missing, refused.Error(), "a missing recipe is refused as an unreadable one")
}
