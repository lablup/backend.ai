package recipestore_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// group is a resource group the project and the domain use, in the project, or in another one
// the member reads nothing of when hidden, with one agent of two devices of the model.
func (e *env) group(t *testing.T, name string, model devicemodelentity.DeviceModelID, hidden *entity.ProjectID) entity.ResourceGroupID {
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
		SELECT $1, id, $2 FROM resource_slot_types WHERE slot_name = 'cuda.mem'`, agent, memory*devices)
	return id
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

// launcher makes the member a member of the project that creates sessions and reads its
// resource groups.
func (e *env) launcher(t *testing.T) {
	t.Helper()
	seed.Join(t, e.pool, seed.Membership{Project: e.project, User: e.user})
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: entity.SessionKind{}.Type(), Perm: rbac.PermissionCreate},
		{On: entity.ResourceGroupKind{}.Type(), Perm: rbac.PermissionRead},
	}})
}

func (e *env) suggest(t *testing.T, made recipe.Recipe) recipe.SuggestResult {
	t.Helper()
	got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
	require.NoError(t, err)
	return got
}

// told is a suggestion or an exclusion as configuration and group.
func told(c recipe.Combination) string { return c.Configuration + " " + c.ResourceGroupID.String() }

func suggested(got recipe.SuggestResult) []string {
	var out []string
	for _, s := range got.Suggested {
		out = append(out, told(s.Combination))
	}
	return out
}

func TestSuggestTellsTheVerifiedFirstWithReasons(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	h, a := e.group(t, "h", e.h100, nil), e.group(t, "a", e.a100, nil)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	e.exec(t, `UPDATE recipe_device_supports SET status = 'verified', verified_at = now() WHERE configuration_id = $1`,
		made.Revision.Configurations[1].ID)

	got := e.suggest(t, made)
	require.Equal(t, []string{"a100 " + a.String(), "h100 " + h.String()}, suggested(got))
	require.True(t, got.Suggested[0].Verified)
	require.False(t, got.Suggested[1].Verified)
	for _, s := range got.Suggested {
		require.Empty(t, s.Waits)
		require.Empty(t, s.InputsToChoose)
	}
	require.Len(t, got.Excluded, 2)
	for _, x := range got.Excluded {
		require.Len(t, x.Reasons, 1)
		require.Equal(t, recipe.ExcludedNotNamed, x.Reasons[0].Type)
	}
	require.Equal(t, made.Revision.ID, got.RevisionID)
	require.Equal(t, made.Revision.Configurations[0].ID, got.ConfigurationIDs["h100"])
}

func TestSuggestTellsTheInputsToChoose(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	in := e.input(t, "required")
	in.Inputs[0].Required, in.Inputs[0].DefaultVFolderID = true, nil
	made, err := e.store.Create(e.member, in)
	require.NoError(t, err)
	got := e.suggest(t, made)
	require.Len(t, got.Suggested, 1)
	require.Equal(t, []string{"data"}, got.Suggested[0].InputsToChoose)
}

func TestSuggestNeedsTheCreateOfTheKind(t *testing.T) {
	e := newEnv(t)
	e.group(t, "h", e.h100, nil)
	in := e.input(t, "public")
	in.ScopeType, in.Inputs = recipe.ScopePublic, nil
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	_, err = e.store.Suggest(e.outsider, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
	require.ErrorIs(t, err, errcode.Forbidden)
}

func TestSuggestLeavesOutAnUnreadableGroup(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	h := e.group(t, "h", e.h100, nil)
	other := seed.NewProject(t, e.pool, seed.Project{Domain: e.domain})
	hidden := e.group(t, "secret", e.a100, &other)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)

	got := e.suggest(t, made)
	require.Equal(t, []string{"h100 " + h.String()}, suggested(got))
	for _, x := range got.Excluded {
		require.NotEqual(t, hidden, x.ResourceGroupID)
	}
	require.NotContains(t, fmt.Sprintf("%+v", got), "secret")
}

func TestSuggestTellsTheLimits(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)

	got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project, Replicas: ptr(int32(3))})
	require.NoError(t, err)
	require.Len(t, got.Suggested, 1)
	require.Equal(t, []recipe.WaitType{recipe.WaitResources}, got.Suggested[0].Waits, "two devices do not hold three replicas")

	policy := seed.NewResourcePolicy(t, e.pool, seed.ResourcePolicy{DefaultForUnspecified: "LIMITED"})
	e.exec(t, `UPDATE users SET resource_policy_id = $1 WHERE id = $2`, policy, e.user)
	got = e.suggest(t, made)
	require.Empty(t, got.Suggested)
	var over int
	for _, x := range got.Excluded {
		if slices.ContainsFunc(x.Reasons, func(r recipe.ExclusionReason) bool { return r.Type == recipe.ExcludedOverLimit }) {
			over++
		}
	}
	require.Equal(t, 1, over)
}

func TestSuggestReadsWithAFixedNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	count := func(made recipe.Recipe) int {
		e.statements.total = 0
		got := e.suggest(t, made)
		require.NotEmpty(t, got.Suggested)
		return e.statements.total
	}
	small, err := e.store.Create(e.member, e.input(t, "small"))
	require.NoError(t, err)
	one := count(small)

	in := e.input(t, "large")
	for i := range 4 {
		in.Configurations = append(in.Configurations, recipe.Configuration{
			Name: fmt.Sprintf("more-%d", i), Order: int32(3 + i), Condition: named(e.h100),
		})
	}
	large, err := e.store.Create(e.member, in)
	require.NoError(t, err)
	for i := range 3 {
		e.group(t, fmt.Sprintf("g%d", i), e.h100, nil)
	}
	require.Equal(t, one, count(large))
}

// A reference the recipe saved for another user may be one the caller cannot read.
func TestSuggestNeverTellsAnUnreadableReference(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	other := seed.NewProject(t, e.pool, seed.Project{Domain: e.domain})
	image := e.addImage(t, other)
	in := e.input(t, "hidden")
	in.ScopeType, in.ProjectID, in.Common = recipe.ScopeProject, &e.project, common(t, image)
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)

	got := e.suggest(t, made)
	require.Empty(t, got.Suggested)
	require.True(t, slices.ContainsFunc(got.Excluded, func(x recipe.Exclusion) bool {
		return slices.ContainsFunc(x.Reasons, func(r recipe.ExclusionReason) bool { return r.Type == recipe.ExcludedImage })
	}))
	require.NotContains(t, fmt.Sprintf("%+v", got), image.String())
}
