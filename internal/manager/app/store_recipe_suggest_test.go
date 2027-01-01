package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

const (
	storePortOnly    = `{"models":[{"name":"m","model_path":"/models","service":{"port":8000}}]}`
	storeServed      = `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`
	storeNoPort      = `{}`
	storeOwnPort     = `{"models":[{"name":"m","service":{"port":8000}}]}`
	storeModelFolder = "model"
)

// storeMemorySlots are the slots of a GPU request a deployment takes.
const storeMemorySlots = `{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"},{"slotName":"cuda.mem","quantity":"1073741824"}`

type storeRecipeAudit struct{}

func (storeRecipeAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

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

// storeModelEnv is the recipe start env with the recipe store and a member of the project that
// creates and updates model deployments.
type storeModelEnv struct {
	recipeStartEnv
	store       *recipestore.Store
	deployments storeModelCreate
	project     entity.ProjectID
	admin       context.Context
	member      context.Context
}

func newStoreModelEnv(t *testing.T) storeModelEnv {
	t.Helper()
	e := newRecipeStartEnv(t)
	pool, w := e.pool, e.w
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	wake, err := wakeup.New(pool, wakeup.Options{})
	require.NoError(t, err)
	store, err := recipestore.New(recipestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: storeRecipeAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	require.NoError(t, err)

	user, project := entity.NewID[entity.UserKind](w.User), entity.NewID[entity.ProjectKind](w.Project)
	require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		folder := entity.NewID[entity.VFolderKind](e.folder).Runtime()
		return graph.New().ProvisionIn(t.Context(), tx, folder, []entity.RuntimeID{project.Runtime()})
	}))
	seed.Join(t, pool, seed.Membership{Project: project, User: user})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate},
	}})
	seed.NewRole(t, pool, seed.Role{Scope: singletons.Public, Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	return storeModelEnv{
		recipeStartEnv: e, store: store, deployments: deploymentstoretest.New(t, pool), project: project,
		admin:  actorContext(t.Context(), entity.NewID[entity.UserKind](w.NewUser(t)), rbac.Superadmin),
		member: actorContext(t.Context(), user, rbac.User),
	}
}

func (e storeModelEnv) scan(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.pool.QueryRow(t.Context(), sql, args...).Scan(&id))
	return id
}

func (e storeModelEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

func (e storeModelEnv) suggest(t *testing.T, made recipe.Recipe) recipe.SuggestResult {
	t.Helper()
	got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
	require.NoError(t, err)
	return got
}

// variant is a runtime variant with the default model definition.
func (e storeModelEnv) variant(t *testing.T, definition string) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO runtime_variants (name, default_model_definition)
		VALUES (gen_random_uuid()::text, $1) RETURNING id`, definition)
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
		`"runtimeVariantId":"`+r.variant.String()+`","imageId":"`+e.w.Image.String()+`","resourceSlots":[`+storeMemorySlots+`]}}`))
	require.NoError(t, err)
	folder := recipe.Input{
		Name: storeModelFolder, Type: recipe.InputVFolder, Required: true, Target: recipe.Target{MountDestination: new("/models")},
	}
	made, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "r-" + uuid.Must(uuid.NewV7()).String(), Kind: recipe.KindModelDeployment, ScopeType: recipe.ScopePublic,
		Common: common, Inputs: append([]recipe.Input{folder}, r.inputs...),
		Configurations: []recipe.Configuration{{Name: "h100", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{entity.NewID[devicemodelentity.Kind](e.model)}}}},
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
			ModelMount:   &deployment.ModelMountInput{VFolderID: entity.NewID[entity.VFolderKind](e.folder)},
		},
	})
	return err
}

func TestSuggestLeavesOutAModelDefinitionNoCreateServes(t *testing.T) {
	t.Parallel()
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
	withPort, withoutPort, command, noCommand := e.variant(t, storeServed), e.variant(t, storeNoPort),
		e.variant(t, storeServed), e.variant(t, storePortOnly)
	group := e.scan(t, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`)
	frontend := func(port int) string {
		return fmt.Sprintf(`"ingressFrontends":[{"targetPort":%d,"ingressGatewayGroupId":"%s"}],`, port, group)
	}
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
		"a frontend port of the definition": {recipe: storeModelRecipe{variant: withPort, top: frontend(8000)}},
		"a frontend port the definition lacks": {
			recipe: storeModelRecipe{variant: withPort, top: frontend(9000)}, refused: "targetPort 9000",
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

// The ports of a runtime variant that reads the model folder are not known to a suggestion, but
// they are preopen ones: a recipe with no list needs the default group as its create does.
func TestSuggestNeedsTheDefaultGroupOfAModelDefinitionFromTheFolder(t *testing.T) {
	t.Parallel()
	e := newStoreModelEnv(t)
	files := e.variant(t, storeServed)
	e.exec(t, `UPDATE runtime_variants SET reads_vfolder_config_files = true WHERE id = $1`, files)
	made := e.recipeOf(t, storeModelRecipe{variant: files})
	require.NotEmpty(t, e.suggest(t, made).Suggested)
	require.NoError(t, e.create(made))

	e.exec(t, `DELETE FROM entity_ingress_gateway_group_relations WHERE entity_id = $1`, e.project.UUID())
	require.Empty(t, e.suggest(t, made).Suggestions)
	require.ErrorIs(t, e.create(made), errcode.InvalidInput)
}
