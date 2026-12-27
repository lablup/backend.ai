package recipestore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// verified are the verified supports, by configuration name and device model.
func (e *env) verified(t *testing.T, id recipeentity.RecipeID) map[string]devicemodelentity.DeviceModelID {
	t.Helper()
	v, err := e.store.Get(e.admin, id)
	require.NoError(t, err)
	out := map[string]devicemodelentity.DeviceModelID{}
	for _, s := range v.Revision.Supports {
		if s.Status != recipe.StatusVerified {
			continue
		}
		for _, c := range v.Revision.Configurations {
			if c.ID == *s.ConfigurationID {
				var model devicemodelentity.DeviceModelID
				if s.DeviceModelID != nil {
					model = *s.DeviceModelID
				}
				out[c.Name] = model
			}
		}
	}
	return out
}

func (e *env) updater(t *testing.T) {
	t.Helper()
	seed.NewRole(t, e.pool, seed.Role{Scope: e.user.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionUpdate},
	}})
}

func mark(v recipe.Recipe, configuration int, model *devicemodelentity.DeviceModelID) recipe.DeviceMarkInput {
	return recipe.DeviceMarkInput{RecipeID: v.ID, ConfigurationID: v.Revision.Configurations[configuration].ID, DeviceModelID: model}
}

func TestVerifyMarksOneDeviceAndKeepsTheFirstMark(t *testing.T) {
	e := newEnv(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	h100 := mark(made, 0, &e.h100)

	_, err = e.store.VerifyDevice(e.member, h100)
	require.ErrorIs(t, err, errcode.Forbidden, "the owner of the test has no UPDATE yet")
	e.updater(t)
	_, err = e.store.VerifyDevice(e.outsider, h100)
	require.ErrorIs(t, err, errcode.Forbidden)

	first, err := e.store.VerifyDevice(e.member, h100)
	require.NoError(t, err)
	require.Equal(t, recipe.StatusVerified, first.Status)
	require.Equal(t, e.user, *first.VerifiedBy)
	require.NotNil(t, first.VerifiedAt)
	got, err := e.store.Get(e.member, made.ID)
	require.NoError(t, err)
	require.Contains(t, got.Revision.Supports, first)
	require.Equal(t, map[string]devicemodelentity.DeviceModelID{"h100": e.h100}, e.verified(t, made.ID))
	require.Equal(t, made.Revision.ID, got.Revision.ID)
	require.Equal(t, int32(1), got.Revision.Number)
	require.True(t, got.UpdatedAt.After(made.UpdatedAt))

	// A second mark, by another user, keeps the user and the time of the first.
	again, err := e.store.VerifyDevice(e.admin, h100)
	require.NoError(t, err)
	require.Equal(t, first, again)

	removed, err := e.store.UnverifyDevice(e.member, h100)
	require.NoError(t, err)
	require.Equal(t, first.ID, removed.ID)
	require.Equal(t, recipe.StatusUnverified, removed.Status)
	require.Nil(t, removed.VerifiedBy)
	require.Nil(t, removed.VerifiedAt)
	require.Empty(t, e.verified(t, made.ID))
	twice, err := e.store.UnverifyDevice(e.member, h100)
	require.NoError(t, err)
	require.Equal(t, removed, twice)
}

func TestVerifyAGenericAndACPUConfiguration(t *testing.T) {
	e := newEnv(t)
	model := func(name string, memory int) devicemodelentity.DeviceModelID {
		return entity.NewID[devicemodelentity.Kind](e.scan(t,
			`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, $2) RETURNING id`, name, memory))
	}
	l40, small, unsupported := model("L40", 48), model("T4", 16), model("V100", 32)
	in := e.input(t, "generic")
	in.ScopeType, in.Inputs = recipe.ScopePublic, nil
	in.Configurations = append(in.Configurations[:1],
		recipe.Configuration{Name: "any", Order: 2, Condition: recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "24"}}},
	)
	in.Unsupported = []recipe.UnsupportedDevice{{DeviceModelID: unsupported, Reason: "too old"}}
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)

	_, err = e.store.VerifyDevice(e.member, mark(made, 1, &l40))
	require.ErrorIs(t, err, errcode.Forbidden, "a public recipe is verified by a superadmin")

	missing := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	for name, m := range map[string]recipe.DeviceMarkInput{
		"below the minimum memory":             mark(made, 1, &small),
		"unsupported":                          mark(made, 1, &unsupported),
		"named by another configuration":       mark(made, 1, &e.h100),
		"no device model for a generic one":    mark(made, 1, nil),
		"not named by the configuration":       mark(made, 0, &l40),
		"no device model for a named one":      mark(made, 0, nil),
		"a device model that does not exist":   mark(made, 1, &missing),
		"unsupported in a named configuration": mark(made, 0, &unsupported),
	} {
		for _, op := range []func(context.Context, recipe.DeviceMarkInput) (recipe.DeviceSupport, error){e.store.VerifyDevice, e.store.UnverifyDevice} {
			_, err := op(e.admin, m)
			require.ErrorIs(t, err, errcode.InvalidInput, name)
		}
	}

	first, err := e.store.VerifyDevice(e.admin, mark(made, 1, &l40))
	require.NoError(t, err)
	require.Equal(t, map[string]devicemodelentity.DeviceModelID{"any": l40}, e.verified(t, made.ID))
	got, err := e.store.Get(e.admin, made.ID)
	require.NoError(t, err)
	require.Empty(t, got.Revision.Configurations[1].Condition.DeviceModelIDs, "a generic condition names no device")
	again, err := e.store.VerifyDevice(e.admin, mark(made, 1, &l40))
	require.NoError(t, err)
	require.Equal(t, first, again)

	removed, err := e.store.UnverifyDevice(e.admin, mark(made, 1, &l40))
	require.NoError(t, err)
	require.Equal(t, first.ID, removed.ID)
	require.Equal(t, recipe.StatusUnverified, removed.Status)
	twice, err := e.store.UnverifyDevice(e.admin, mark(made, 1, &l40))
	require.NoError(t, err)
	require.Equal(t, removed, twice)

	// A device that was never marked: two unmarks leave one unverified support.
	a40 := model("A40", 48)
	never, err := e.store.UnverifyDevice(e.admin, mark(made, 1, &a40))
	require.NoError(t, err)
	require.Equal(t, recipe.StatusUnverified, never.Status)
	still, err := e.store.UnverifyDevice(e.admin, mark(made, 1, &a40))
	require.NoError(t, err)
	require.Equal(t, never, still)

	cpu, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "cpu", Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &e.project,
		Common:         settings(t, `{}`),
		Configurations: []recipe.Configuration{{Name: "cpu", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}}},
	})
	require.NoError(t, err)
	_, err = e.store.VerifyDevice(e.admin, mark(cpu, 0, &l40))
	require.ErrorIs(t, err, errcode.InvalidInput)
	marked, err := e.store.VerifyDevice(e.admin, mark(cpu, 0, nil))
	require.NoError(t, err)
	require.Equal(t, recipe.StatusVerified, marked.Status)
	require.Nil(t, marked.DeviceModelID)
}

// A support that a generic configuration has for a device another configuration names by now:
// it is not marked again, and its mark is removed.
func TestVerifyChecksTheSupportAGenericConfigurationAlreadyHas(t *testing.T) {
	e := newEnv(t)
	in := e.input(t, "named later")
	in.Configurations[1] = recipe.Configuration{Name: "any", Order: 2,
		Condition: recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "50"}}}
	made, err := e.store.Create(e.member, in)
	require.NoError(t, err)
	device := mark(made, 1, &e.a100)
	_, err = e.store.VerifyDevice(e.admin, device)
	require.NoError(t, err)
	_, err = e.pool.Exec(t.Context(), `UPDATE recipe_device_supports SET device_model_id = $2 WHERE configuration_id = $1`,
		made.Revision.Configurations[0].ID, e.a100)
	require.NoError(t, err)

	_, err = e.store.VerifyDevice(e.admin, device)
	require.ErrorIs(t, err, errcode.InvalidInput, "a verified support")
	removed, err := e.store.UnverifyDevice(e.admin, device)
	require.NoError(t, err)
	require.Equal(t, recipe.StatusUnverified, removed.Status)
	_, err = e.store.VerifyDevice(e.admin, device)
	require.ErrorIs(t, err, errcode.InvalidInput, "an unverified support")
	require.Zero(t, e.verifiedRows(t))
}

func TestVerifyRefusesADeletedRecipeAndAnotherRevision(t *testing.T) {
	e := newEnv(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	other, err := e.store.Create(e.member, e.input(t, "other"))
	require.NoError(t, err)
	old := mark(made, 0, &e.h100)

	foreign := old
	foreign.ConfigurationID = other.Revision.Configurations[0].ID
	_, err = e.store.VerifyDevice(e.admin, foreign)
	require.ErrorIs(t, err, errcode.NotFound)
	absent := old
	absent.RecipeID = entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7()))
	_, err = e.store.VerifyDevice(e.admin, absent)
	require.ErrorIs(t, err, errcode.NotFound)

	next := e.scan(t, `INSERT INTO recipe_revisions (recipe_id, number) VALUES ($1, 2) RETURNING id`, made.ID)
	_, err = e.pool.Exec(t.Context(), `UPDATE recipes SET current_revision_id = $2 WHERE id = $1`, made.ID, next)
	require.NoError(t, err)
	_, err = e.store.VerifyDevice(e.admin, old)
	require.ErrorIs(t, err, errcode.Conflict)

	_, err = e.pool.Exec(t.Context(), `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, other.ID)
	require.NoError(t, err)
	for _, op := range []func(context.Context, recipe.DeviceMarkInput) (recipe.DeviceSupport, error){e.store.VerifyDevice, e.store.UnverifyDevice} {
		_, err = op(e.admin, mark(other, 0, &e.h100))
		require.ErrorIs(t, err, errcode.Conflict)
	}
}
