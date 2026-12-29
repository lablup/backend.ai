package app_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

type storeRecipeAudit struct{}

func (storeRecipeAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type storeRecipeEnv struct {
	pool    *pgxpool.Pool
	store   *recipestore.Store
	project entity.ProjectID
	domain  entity.DomainID
	// user is a regular user with the READ of the images and folders of the project.
	user    entity.UserID
	admin   context.Context
	member  context.Context
	image   uuid.UUID
	vfolder uuid.UUID
	h100    devicemodelentity.DeviceModelID
}

func storeRecipeActor(id entity.UserID, role rbac.SystemRole) context.Context {
	c := requestctx.WithRequestID(context.Background(), "request-1")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}
func newStoreRecipeEnv(t *testing.T) *storeRecipeEnv {
	t.Helper()
	pool := dbtest.New(t)
	e := &storeRecipeEnv{pool: pool}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	e.store, err = recipestore.New(recipestore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: storeRecipeAudit{}, Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake,
	})
	require.NoError(t, err)

	domain := seed.NewDomain(t, pool, seed.Domain{})
	e.domain = domain
	e.project = seed.NewProject(t, pool, seed.Project{Domain: domain})
	e.user = seed.NewUser(t, pool, seed.User{Domain: domain})
	e.member = storeRecipeActor(e.user, rbac.User)
	e.admin = storeRecipeActor(seed.NewUser(t, pool, seed.User{Domain: domain}), rbac.Superadmin)
	seed.NewRole(t, pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
	}})

	// The role the preset of a user scope makes.
	seed.NewRole(t, pool, seed.Role{Scope: e.user.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead}, {On: recipe.Type(), Perm: rbac.PermissionCreate},
	}})
	seed.NewRole(t, pool, seed.Role{Scope: singletons.Public, Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})

	e.image = e.addImage(t, e.project)
	e.vfolder = e.scan(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('data', $1, '/mnt/data', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, e.project)
	e.node(t, entity.NewID[entity.VFolderKind](e.vfolder).Runtime(), e.project)
	model := `INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`
	e.h100 = entity.NewID[devicemodelentity.Kind](e.scan(t, model, "H100"))
	return e
}
func (e *storeRecipeEnv) scan(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.pool.QueryRow(t.Context(), sql, args...).Scan(&id))
	return id
}

// node puts the entity in the project.
func (e *storeRecipeEnv) node(t *testing.T, id entity.RuntimeID, project entity.ProjectID) {
	t.Helper()
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{project.Runtime()})
	}))
}
func (e *storeRecipeEnv) addImage(t *testing.T, project entity.ProjectID) uuid.UUID {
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
func storePtr[T any](v T) *T { return &v }

// storeMemorySlots are the slots of a GPU request a deployment takes.
func storeMemorySlots() string {
	return `{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"},{"slotName":"cuda.mem","quantity":"1073741824"}`
}
func storeNamed(id devicemodelentity.DeviceModelID) recipe.DeviceCondition {
	return recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{id}}
}

// group is a resource group the project and the domain use, in the project, or in another one
// the member reads nothing of when hidden, with one agent of two devices of the model.
func (e *storeRecipeEnv) group(t *testing.T, name string, model devicemodelentity.DeviceModelID, hidden *entity.ProjectID) entity.ResourceGroupID {
	t.Helper()
	id := entity.NewID[entity.ResourceGroupKind](e.scan(t, `WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id)
		INSERT INTO resource_groups (name, is_public, scheduling_profile_id) SELECT $1, false, p.id FROM p RETURNING id`, name))
	in := e.project
	if hidden != nil {
		in = *hidden
	}
	e.node(t, id.Runtime(), in)
	e.exec(t, `INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2)`, e.project, id)
	e.exec(t, `INSERT INTO domain_resource_group_relations (domain_id, resource_group_id) VALUES ($1, $2)`, e.domain, id)
	agent := e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ($1, $2, '1', 'x86_64') RETURNING id`, "agent-"+name, id)
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('node', $1::uuid::text, 'agent', $1::uuid, 'alive', now(), '{}')`, agent)
	const memory, devices = int64(80) << 30, 2
	e.exec(t, `UPDATE device_models SET memory = $2 WHERE id = $1 AND memory <> $2`, model.UUID(), memory)
	e.exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
		SELECT $1, $2, 'gpu.nvidia.com', 'p', uuid_generate_v7()::text, $3, true FROM generate_series(1, $4::int)`, agent, model.UUID(), memory, devices)
	e.exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity)
		SELECT $1, id, CASE slot_name WHEN 'cuda.mem' THEN $2::bigint WHEN 'mem' THEN $3::bigint ELSE 64 END
		FROM resource_slot_types WHERE slot_name IN ('cpu', 'mem', 'cuda.mem')`, agent, memory*devices, int64(512)<<30)
	return id
}
func (e *storeRecipeEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

// launcher makes the member a member of the project that creates sessions and reads its
// resource groups.
func (e *storeRecipeEnv) launcher(t *testing.T) {
	t.Helper()
	seed.Join(t, e.pool, seed.Membership{Project: e.project, User: e.user})
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: entity.SessionKind{}.Type(), Perm: rbac.PermissionCreate},
		{On: entity.ResourceGroupKind{}.Type(), Perm: rbac.PermissionRead},
	}})
}
func (e *storeRecipeEnv) suggest(t *testing.T, made recipe.Recipe) recipe.SuggestResult {
	t.Helper()
	got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
	require.NoError(t, err)
	return got
}

const (
	storePortOnly    = `{"models":[{"name":"m","model_path":"/models","service":{"port":8000}}]}`
	storeServed      = `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`
	storeNoPort      = `{}`
	storeOwnPort     = `{"models":[{"name":"m","service":{"port":8000}}]}`
	storeModelFolder = "model"
)

// storeModelCreate is the create of a model deployment of the deployment store.
type storeModelCreate interface {
	CreateModel(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.ModelDeployment, error)
}

// storeModelCreator is the model deployment create of the API server over the store, which is given
// no model definition file.
type storeModelCreator struct {
	deploymentapi.Ops
	store storeModelCreate
}

func (c storeModelCreator) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	return c.store.CreateModel(ctx, in, deployment.ModelFile{Asked: true})
}

// storeModelEnv is env with a member that creates and updates model deployments in the group.
type storeModelEnv struct {
	*storeRecipeEnv
	group       entity.ResourceGroupID
	deployments storeModelCreate
}

func newStoreModelEnv(t *testing.T) storeModelEnv {
	t.Helper()
	e := newStoreRecipeEnv(t)
	e.launcher(t)
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: modeldeployment.Kind{}.Type(), Perm: rbac.PermissionCreate},
		{On: modeldeployment.Kind{}.Type(), Perm: rbac.PermissionUpdate},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate},
	}})
	group := e.group(t, "h", e.h100, nil)
	return storeModelEnv{storeRecipeEnv: e, group: group, deployments: deploymentstoretest.New(t, e.pool)}
}

// variant is a runtime variant with the default model definition.
func (e storeModelEnv) variant(t *testing.T, definition string, readsFiles bool) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO runtime_variants (name, default_model_definition, reads_vfolder_config_files)
		VALUES (gen_random_uuid()::text, $1, $2) RETURNING id`, definition, readsFiles)
}
func (e storeModelEnv) preset(t *testing.T, variant uuid.UUID, target, valueType string) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES ($1, gen_random_uuid()::text, 100, $2, $3, 'KEY') RETURNING id`, variant, target, valueType)
}

// storeModelRecipe is a model deployment recipe of the variant; extra is written in the initial
// revision and top beside it, and inputs are asked beside the model folder.
type storeModelRecipe struct {
	variant    uuid.UUID
	top, extra string
	inputs     []recipe.Input
}

func (e storeModelEnv) recipeOf(t *testing.T, r storeModelRecipe) recipe.Recipe {
	t.Helper()
	common, err := recipe.Parse(recipe.KindModelDeployment, []byte(`{`+r.top+`"initialRevision":{`+r.extra+
		`"runtimeVariantId":"`+r.variant.String()+`","imageId":"`+e.image.String()+`","resourceSlots":[`+storeMemorySlots()+`]}}`))
	require.NoError(t, err)
	folder := recipe.Input{
		Name: storeModelFolder, Type: recipe.InputVFolder, Required: true, Target: recipe.Target{MountDestination: storePtr("/models")},
	}
	made, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "r-" + uuid.Must(uuid.NewV7()).String(), Kind: recipe.KindModelDeployment, ScopeType: recipe.ScopePublic,
		Common: common, Inputs: append([]recipe.Input{folder}, r.inputs...),
		Configurations: []recipe.Configuration{{Name: "h100", Order: 1, Condition: storeNamed(e.h100)}},
	})
	require.NoError(t, err)
	return made
}

// create is createModelDeployment naming the recipe, with the model folder and the values.
func (e storeModelEnv) create(made recipe.Recipe, values ...deployment.PresetValueInput) error {
	api := recipeapi.WithModelRecipes(storeModelCreator{store: e.deployments}, e.store)
	_, err := api.CreateModel(e.member, deployment.CreateInput{
		ProjectID: e.project, Name: "m-" + uuid.Must(uuid.NewV7()).String(),
		Recipe: &recipeentity.Request{RecipeID: made.ID},
		Revision: deployment.RevisionInput{
			PresetValues: values,
			ModelMount:   &deployment.ModelMountInput{VFolderID: entity.NewID[entity.VFolderKind](e.vfolder)},
		},
	})
	return err
}
func TestSuggestLeavesOutAModelDefinitionNoCreateServes(t *testing.T) {
	e := newStoreModelEnv(t)
	value := func(preset uuid.UUID, v string) string {
		return `"presetValues":[{"runtimeVariantPresetId":"` + preset.String() + `","value":"` + v + `"}],`
	}
	input := func(preset uuid.UUID, required bool) []recipe.Input {
		return []recipe.Input{{
			Name: "arg", Type: recipe.InputText, Required: required,
			Target: recipe.Target{RuntimeVariantPresetID: new(recipe.NewReference(preset))},
		}}
	}
	withPort, withoutPort, command, noCommand := e.variant(t, storeServed, false), e.variant(t, storeNoPort, false),
		e.variant(t, storeServed, false), e.variant(t, storePortOnly, false)
	args, argsOfCommand := e.preset(t, noCommand, "args", "str"), e.preset(t, command, "args", "str")
	env, flag := e.preset(t, noCommand, "env", "str"), e.preset(t, noCommand, "args", "flag")
	badName := e.preset(t, noCommand, "env", "str")
	e.exec(t, `UPDATE runtime_variant_presets SET key = 'A=B' WHERE id = $1`, badName)
	cases := map[string]struct {
		recipe storeModelRecipe
		// refused is why the create refuses the recipe, empty when it takes it.
		refused string
		values  []deployment.PresetValueInput
	}{
		"a route port of the definition": {recipe: storeModelRecipe{variant: withPort, top: `"routePort":8000,`}},
		"a route port the definition lacks": {
			recipe: storeModelRecipe{variant: withPort, top: `"routePort":9000,`}, refused: "routePort 9000",
		},
		"no port": {recipe: storeModelRecipe{variant: withoutPort}, refused: "service.port is needed"},
		"a port of the definition of the recipe": {
			recipe: storeModelRecipe{variant: withoutPort, extra: `"modelDefinition":` + storeOwnPort + `,`},
		},
		"an argument with a start command": {recipe: storeModelRecipe{variant: command, extra: value(argsOfCommand, "v")}},
		"an argument without a start command": {
			recipe: storeModelRecipe{variant: noCommand, extra: value(args, "v")}, refused: "needs a start command",
		},
		"an environment variable without a start command": {recipe: storeModelRecipe{variant: noCommand, extra: value(env, "v")}},
		"a flag set off without a start command":          {recipe: storeModelRecipe{variant: noCommand, extra: value(flag, "false")}},
		"an environment variable no kernel takes": {
			recipe: storeModelRecipe{variant: noCommand, extra: value(badName, "v")}, refused: `"A=B" is not a valid name`,
		},
		"an optional argument input without a start command": {recipe: storeModelRecipe{variant: noCommand, inputs: input(args, false)}},
		"a required argument input without a start command": {
			recipe: storeModelRecipe{variant: noCommand, inputs: input(args, true)}, refused: "needs a start command",
			values: []deployment.PresetValueInput{{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](args), Value: "v"}},
		},
		"a required flag input, which may be off": {
			recipe: storeModelRecipe{variant: noCommand, inputs: input(flag, true)},
			values: []deployment.PresetValueInput{{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](flag), Value: "false"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			made := e.recipeOf(t, c.recipe)
			got := e.suggest(t, made)
			err := e.create(made, c.values...)
			if c.refused == "" {
				require.NotEmpty(t, got.Suggested)
				require.NoError(t, err)
				return
			}
			require.Empty(t, got.Suggestions)
			require.ErrorIs(t, err, errcode.InvalidInput)
			require.ErrorContains(t, err, c.refused)
		})
	}
}
