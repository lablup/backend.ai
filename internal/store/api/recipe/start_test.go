package recipestore_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// start settles a create of a session of the member from the recipe.
func (e *env) start(made recipe.Recipe, written recipe.Settings) (recipe.Started, error) {
	return e.store.Start(e.member, recipe.StartInput{
		SuggestInput: recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project},
		Kind:         recipe.KindSession, Written: written,
	})
}

// A configuration the request cannot be merged with is left out, and the next one is taken.
func TestStartLeavesOutAConfigurationTheRequestDoesNotFit(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	common, err := recipe.Parse(recipe.KindSession, []byte(`{"imageId":"`+e.image.String()+`","resources":[{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"}]}`))
	require.NoError(t, err)
	settings := func(kind string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindSession, []byte(`{"sessionType":"`+kind+`"}`))
		require.NoError(t, err)
		return s
	}
	cpu := recipe.DeviceCondition{Type: recipe.ConditionCPU}
	made, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "r", Kind: recipe.KindSession, ScopeType: recipe.ScopePublic, Common: common,
		Configurations: []recipe.Configuration{
			{Name: "interactive", Order: 1, Settings: settings("INTERACTIVE"), Condition: cpu},
			{Name: "batch", Order: 2, Settings: settings("BATCH"), Condition: cpu},
		},
	})
	require.NoError(t, err)
	var written recipe.SessionSettings
	require.NoError(t, json.Unmarshal([]byte(`{"batch":{"startupCommand":"run"}}`), &written))

	got, err := e.start(made, &written)
	require.NoError(t, err)
	require.Equal(t, made.Revision.Configurations[1].ID, *got.Recipe.Source.ConfigurationID)

	// With no configuration left, the refusal names each one with its reason, without the code.
	both, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "both", Kind: recipe.KindSession, ScopeType: recipe.ScopePublic, Common: common,
		Configurations: []recipe.Configuration{
			{Name: "first", Order: 1, Settings: settings("INTERACTIVE"), Condition: cpu},
			{Name: "second", Order: 2, Settings: settings("INTERACTIVE"), Condition: cpu},
		},
	})
	require.NoError(t, err)
	_, err = e.start(both, &written)
	require.ErrorIs(t, err, errcode.InvalidInput)
	require.ErrorContains(t, err, "first: ")
	require.ErrorContains(t, err, "second: ")
	require.Equal(t, 1, strings.Count(err.Error(), "recipe_create_"), err.Error())
}

// A CPU configuration that a session profile gives a GPU is neither suggested nor started.
func TestSuggestLeavesOutACPUConfigurationAProfileGivesAGPU(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	group := e.group(t, "h", e.h100, nil)
	e.profile(t, group, 1)
	// An installation may still have the slot type cuda.device.
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cuda.device', 'count') ON CONFLICT DO NOTHING`)
	e.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
		SELECT session_profile_id, t.id, 1 FROM resource_groups, resource_slot_types t
		WHERE resource_groups.id = $1 AND t.slot_name = 'cuda.device'
		ON CONFLICT DO NOTHING`, group)
	made := e.cpuOnly(t, recipe.KindSession, `{"imageId":"`+e.image.String()+`"}`)

	require.Empty(t, e.suggest(t, made).Suggestions)
	_, err := e.start(made, nil)
	require.ErrorContains(t, err, "h100: a CPU configuration requests no GPU")
}

// A deployment recipe on a deployment a model deployment owns is the conflict of the add of a
// revision of the deployment API.
func TestStartOnADeploymentOfAModelDeploymentIsAConflict(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	group := e.group(t, "h", e.h100, nil)
	_, id := e.deployed(t, group, recipe.KindModelDeployment)
	made, _ := e.deployed(t, group, recipe.KindDeployment)
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
		{On: modeldeployment.Kind{}.Type(), Perm: rbac.PermissionUpdate},
	}})
	_, err := e.store.Start(e.member, recipe.StartInput{
		SuggestInput: recipe.SuggestInput{RecipeID: made.ID, DeploymentID: &id}, Kind: recipe.KindDeployment,
	})
	require.ErrorIs(t, err, errcode.Conflict)
	require.ErrorContains(t, err, "add a model revision with the model deployment API")
}
