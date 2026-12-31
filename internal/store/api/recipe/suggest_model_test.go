package recipestore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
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
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate},
	}})
	group := e.group(t, "h", e.h100, nil)
	// A recipe with no list is suggested where the default authenticated group can be used.
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, e.pool, e.domain.UUID(), e.project.UUID())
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

// The create of the store refuses what the suggestions leave out, so the rule is one.
func TestTheCreateRefusesTheModelDefinitionsASuggestionLeavesOut(t *testing.T) {
	e := newModelEnv(t)
	noCommand := e.variant(t, portOnly, false)
	cases := map[string]struct {
		variant uuid.UUID
		// listed is the target port of the list of a recipe, 0 with no list.
		listed  int32
		values  []deployment.PresetValueInput
		refused string
	}{
		"a listed port the definition lacks": {variant: e.variant(t, served, false), listed: 9000, refused: "targetPort 9000"},
		"no port":                            {variant: e.variant(t, noPort, false), refused: "service.port is needed"},
		"an argument without a start command": {
			variant: noCommand, refused: "needs a start command",
			values: []deployment.PresetValueInput{{
				RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](e.preset(t, noCommand, "args", "str")), Value: "v",
			}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var listed []deployment.ComponentFrontend
			if c.listed != 0 {
				group := e.scan(t, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`)
				listed = []deployment.ComponentFrontend{{GroupID: entity.NewID[ingressgatewaygroup.Kind](group), TargetPort: &c.listed}}
			}
			_, err := e.deployments.CreateModel(e.member, deployment.CreateInput{
				ProjectID: e.project, ResourceGroupID: e.group, Name: "m-" + uuid.Must(uuid.NewV7()).String(), RecipeFrontends: listed,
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
// missing, and an added revision takes no ingress frontends.
func TestSuggestKeepsWhatItDoesNotJudgeOfAModelDefinition(t *testing.T) {
	e := newModelEnv(t)
	files := e.variant(t, noPort, true)
	made := e.recipeOf(t, modelRecipe{variant: files})
	require.NotEmpty(t, e.suggest(t, made).Suggested)

	_, id := e.deployed(t, e.group, recipe.KindModelDeployment)
	added := func(r modelRecipe) recipe.SuggestResult {
		got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: e.recipeOf(t, r).ID, DeploymentID: &id})
		require.NoError(t, err)
		return got
	}
	// The list of the recipe is of the deployment, which an added revision does not take.
	unused := `"ingressFrontends":[{"targetPort":9000,"ingressGatewayGroupId":"` +
		e.scan(t, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`).String() + `"}],`
	require.NotEmpty(t, added(modelRecipe{variant: e.variant(t, served, false), top: unused}).Suggested)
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
