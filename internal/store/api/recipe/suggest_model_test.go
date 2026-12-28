package recipestore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
)

const (
	portOnly    = `{"models":[{"name":"m","model_path":"/models","service":{"port":8000}}]}`
	served      = `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`
	noPort      = `{}`
	ownPort     = `{"models":[{"name":"m","service":{"port":8000}}]}`
	modelFolder = "model"
)

// modelStore is the create of a model deployment of the deployment store.
type modelStore interface {
	CreateModel(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.ModelDeployment, error)
}

// modelCreator is the model deployment create of the API server over the store, which is given
// no model definition file.
type modelCreator struct {
	deploymentapi.Ops
	store modelStore
}

func (c modelCreator) CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error) {
	return c.store.CreateModel(ctx, in, deployment.ModelFile{Asked: true})
}

// modelEnv is env with a member that creates and updates model deployments in the group.
type modelEnv struct {
	*env
	group       entity.ResourceGroupID
	deployments modelStore
}

func newModelEnv(t *testing.T) modelEnv {
	t.Helper()
	e := newEnv(t)
	e.launcher(t)
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: modeldeployment.Kind{}.Type(), Perm: rbac.PermissionCreate},
		{On: modeldeployment.Kind{}.Type(), Perm: rbac.PermissionUpdate},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate},
	}})
	group := e.group(t, "h", e.h100, nil)
	return modelEnv{env: e, group: group, deployments: deploymentstoretest.New(t, e.pool)}
}

// variant is a runtime variant with the default model definition.
func (e modelEnv) variant(t *testing.T, definition string, readsFiles bool) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO runtime_variants (name, default_model_definition, reads_vfolder_config_files)
		VALUES (gen_random_uuid()::text, $1, $2) RETURNING id`, definition, readsFiles)
}

func (e modelEnv) preset(t *testing.T, variant uuid.UUID, target, valueType string) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES ($1, gen_random_uuid()::text, 100, $2, $3, 'KEY') RETURNING id`, variant, target, valueType)
}

// modelRecipe is a model deployment recipe of the variant; extra is written in the initial
// revision and top beside it, and inputs are asked beside the model folder.
type modelRecipe struct {
	variant    uuid.UUID
	top, extra string
	inputs     []recipe.Input
}

func (e modelEnv) recipeOf(t *testing.T, r modelRecipe) recipe.Recipe {
	t.Helper()
	common, err := recipe.Parse(recipe.KindModelDeployment, []byte(`{`+r.top+`"initialRevision":{`+r.extra+
		`"runtimeVariantId":"`+r.variant.String()+`","imageId":"`+e.image.String()+`","resourceSlots":[`+memorySlots()+`]}}`))
	require.NoError(t, err)
	folder := recipe.Input{
		Name: modelFolder, Type: recipe.InputVFolder, Required: true, Target: recipe.Target{MountDestination: ptr("/models")},
	}
	made, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "r-" + uuid.Must(uuid.NewV7()).String(), Kind: recipe.KindModelDeployment, ScopeType: recipe.ScopePublic,
		Common: common, Inputs: append([]recipe.Input{folder}, r.inputs...),
		Configurations: []recipe.Configuration{{Name: "h100", Order: 1, Condition: named(e.h100)}},
	})
	require.NoError(t, err)
	return made
}

// create is createModelDeployment naming the recipe, with the model folder and the values.
func (e modelEnv) create(made recipe.Recipe, values ...deployment.PresetValueInput) error {
	api := recipeapi.WithModelRecipes(modelCreator{store: e.deployments}, e.store)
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
	e := newModelEnv(t)
	value := func(preset uuid.UUID, v string) string {
		return `"presetValues":[{"runtimeVariantPresetId":"` + preset.String() + `","value":"` + v + `"}],`
	}
	input := func(preset uuid.UUID, required bool) []recipe.Input {
		return []recipe.Input{{
			Name: "arg", Type: recipe.InputText, Required: required,
			Target: recipe.Target{RuntimeVariantPresetID: new(recipe.NewReference(preset))},
		}}
	}
	withPort, withoutPort, command, noCommand := e.variant(t, served, false), e.variant(t, noPort, false),
		e.variant(t, served, false), e.variant(t, portOnly, false)
	args, argsOfCommand := e.preset(t, noCommand, "args", "str"), e.preset(t, command, "args", "str")
	env, flag := e.preset(t, noCommand, "env", "str"), e.preset(t, noCommand, "args", "flag")
	badName := e.preset(t, noCommand, "env", "str")
	e.exec(t, `UPDATE runtime_variant_presets SET key = 'A=B' WHERE id = $1`, badName)
	cases := map[string]struct {
		recipe modelRecipe
		// refused is why the create refuses the recipe, empty when it takes it.
		refused string
		values  []deployment.PresetValueInput
	}{
		"a route port of the definition": {recipe: modelRecipe{variant: withPort, top: `"routePort":8000,`}},
		"a route port the definition lacks": {
			recipe: modelRecipe{variant: withPort, top: `"routePort":9000,`}, refused: "routePort 9000",
		},
		"no port": {recipe: modelRecipe{variant: withoutPort}, refused: "service.port is needed"},
		"a port of the definition of the recipe": {
			recipe: modelRecipe{variant: withoutPort, extra: `"modelDefinition":` + ownPort + `,`},
		},
		"an argument with a start command": {recipe: modelRecipe{variant: command, extra: value(argsOfCommand, "v")}},
		"an argument without a start command": {
			recipe: modelRecipe{variant: noCommand, extra: value(args, "v")}, refused: "needs a start command",
		},
		"an environment variable without a start command": {recipe: modelRecipe{variant: noCommand, extra: value(env, "v")}},
		"a flag set off without a start command":          {recipe: modelRecipe{variant: noCommand, extra: value(flag, "false")}},
		"an environment variable no kernel takes": {
			recipe: modelRecipe{variant: noCommand, extra: value(badName, "v")}, refused: `"A=B" is not a valid name`,
		},
		"an optional argument input without a start command": {recipe: modelRecipe{variant: noCommand, inputs: input(args, false)}},
		"a required argument input without a start command": {
			recipe: modelRecipe{variant: noCommand, inputs: input(args, true)}, refused: "needs a start command",
			values: []deployment.PresetValueInput{{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](args), Value: "v"}},
		},
		"a required flag input, which may be off": {
			recipe: modelRecipe{variant: noCommand, inputs: input(flag, true)},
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

// The create of the store refuses what the suggestions leave out, so the rule is one.
func TestTheCreateRefusesTheModelDefinitionsASuggestionLeavesOut(t *testing.T) {
	e := newModelEnv(t)
	noCommand := e.variant(t, portOnly, false)
	cases := map[string]struct {
		variant uuid.UUID
		port    *int32
		values  []deployment.PresetValueInput
		refused string
	}{
		"a route port the definition lacks": {variant: e.variant(t, served, false), port: ptr(int32(9000)), refused: "routePort 9000"},
		"no port":                           {variant: e.variant(t, noPort, false), refused: "service.port is needed"},
		"an argument without a start command": {
			variant: noCommand, refused: "needs a start command",
			values: []deployment.PresetValueInput{{
				RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](e.preset(t, noCommand, "args", "str")), Value: "v",
			}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.deployments.CreateModel(e.member, deployment.CreateInput{
				ProjectID: e.project, ResourceGroupID: e.group, Name: "m-" + uuid.Must(uuid.NewV7()).String(), RoutePort: c.port,
				Revision: deployment.RevisionInput{
					RuntimeVariantID: new(entity.NewID[entity.RuntimeVariantKind](c.variant)),
					ImageID:          new(entity.NewID[entity.ImageKind](e.image)), PresetValues: c.values,
					Slots:      []deployment.SlotInput{{SlotName: "cpu", Quantity: "1"}, {SlotName: "mem", Quantity: "1073741824"}},
					ModelMount: &deployment.ModelMountInput{VFolderID: entity.NewID[entity.VFolderKind](e.vfolder)},
				},
			}, deployment.ModelFile{Asked: true})
			require.ErrorIs(t, err, errcode.InvalidInput)
			require.ErrorContains(t, err, c.refused)
		})
	}
}

// A runtime variant that reads the model folder is not judged, as the file may give what is
// missing, and an added revision takes no route port.
func TestSuggestKeepsWhatItDoesNotJudgeOfAModelDefinition(t *testing.T) {
	e := newModelEnv(t)
	files := e.variant(t, noPort, true)
	made := e.recipeOf(t, modelRecipe{variant: files, top: `"routePort":9000,`})
	require.NotEmpty(t, e.suggest(t, made).Suggested)

	_, id := e.deployed(t, e.group, recipe.KindModelDeployment)
	added := func(r modelRecipe) recipe.SuggestResult {
		got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: e.recipeOf(t, r).ID, DeploymentID: &id})
		require.NoError(t, err)
		return got
	}
	require.NotEmpty(t, added(modelRecipe{variant: e.variant(t, served, false), top: `"routePort":9000,`}).Suggested)
	require.Empty(t, added(modelRecipe{variant: e.variant(t, noPort, false)}).Suggestions, "the definition is judged")
}

func TestSuggestReadsTheRuntimeVariantsInOneStatement(t *testing.T) {
	e := newModelEnv(t)
	common := e.recipeOf(t, modelRecipe{variant: e.variant(t, served, false)})
	count := func(made recipe.Recipe) int {
		e.statements.total.Store(0)
		require.NotEmpty(t, e.suggest(t, made).Suggested)
		return int(e.statements.total.Load())
	}
	one := count(common)

	in := recipe.CreateInput{
		Name: "variants", Kind: recipe.KindModelDeployment, ScopeType: recipe.ScopePublic,
		Common: common.Revision.Common, Inputs: common.Revision.Inputs,
	}
	for i, name := range []string{"a", "b", "c"} {
		in.Configurations = append(in.Configurations, recipe.Configuration{Name: name, Order: int32(1 + i), Condition: named(e.h100)})
	}
	several, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	require.Equal(t, one, count(several))
}
