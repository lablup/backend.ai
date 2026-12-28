package recipestore_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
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
		SELECT $1, id, CASE slot_name WHEN 'cuda.mem' THEN $2::bigint WHEN 'mem' THEN $3::bigint ELSE 64 END
		FROM resource_slot_types WHERE slot_name IN ('cpu', 'mem', 'cuda.mem')`, agent, memory*devices, int64(512)<<30)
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
	require.Equal(t, made.Revision.ID, got.Revision.ID)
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
		e.statements.total.Store(0)
		got := e.suggest(t, made)
		require.NotEmpty(t, got.Suggested)
		return int(e.statements.total.Load())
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
	require.NotContains(t, fmt.Sprintf("%+v", got.Suggestions), image.String())
}

func TestSuggestAsksForAFolderTheCallerCannotRead(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	other := seed.NewProject(t, e.pool, seed.Project{Domain: e.domain})
	folder := e.scan(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('hidden', $1, '/mnt/hidden', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, other)
	e.node(t, entity.NewID[entity.VFolderKind](folder).Runtime(), other)
	in := e.input(t, "folder")
	in.ScopeType, in.ProjectID = recipe.ScopeProject, &e.project
	in.Inputs[0].DefaultVFolderID = ptr(recipe.NewReference(folder))
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)

	got := e.suggest(t, made)
	require.NotEmpty(t, got.Suggested)
	require.Equal(t, []string{"data"}, got.Suggested[0].InputsToChoose)
	require.NotContains(t, fmt.Sprintf("%+v", got.Suggestions), folder.String())
}

// allow sets the session types of the resource group.
func (e *env) allow(t *testing.T, group entity.ResourceGroupID, kinds ...string) {
	t.Helper()
	e.exec(t, `UPDATE resource_groups SET allowed_session_types = $2 WHERE id = $1`, group, kinds)
}

func TestSuggestLeavesOutAGroupThatRefusesTheKind(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	h := e.group(t, "h", e.h100, nil)
	batch := e.group(t, "batch-only", e.a100, nil)
	e.allow(t, batch, "batch")
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)

	got := e.suggest(t, made)
	require.Equal(t, []string{"h100 " + h.String()}, suggested(got))
	for _, x := range got.Excluded {
		require.NotEqual(t, batch, x.ResourceGroupID)
	}

	// With every group refusing the kind, no configuration is told as one without a device.
	e.allow(t, h, "batch")
	require.Empty(t, e.suggest(t, made).Suggestions)
}

// deployed is a deployment of the project on the group, with a recipe of its kind.
func (e *env) deployed(t *testing.T, group entity.ResourceGroupID, kind recipe.Kind) (recipe.Recipe, entity.DeploymentID) {
	t.Helper()
	id := entity.NewID[entity.DeploymentKind](e.scan(t, `INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id,
		desired_state, state, state_changed_at, replica_count, desired_replica_count, open_to_public, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, 1, false, now()) RETURNING id`,
		"d-"+string(kind), e.domain, e.project, group, e.user))
	e.node(t, id.Runtime(), e.project)
	if kind == recipe.KindModelDeployment {
		e.exec(t, `INSERT INTO model_deployments (id) VALUES ($1)`, id)
		// An owned deployment is decided as its model deployment, which has a node of its own.
		e.node(t, entity.NewID[modeldeployment.Kind](id.UUID()).Runtime(), e.project)
	}
	var variant string
	var inputs []recipe.Input
	if kind == recipe.KindModelDeployment {
		// A model deployment takes a runtime variant and a model folder.
		variant = `"runtimeVariantId":"` + e.scan(t,
			`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('deployed', $1) RETURNING id`, ownPort).String() + `",`
		inputs = []recipe.Input{{
			Name: "model", Type: recipe.InputVFolder, Required: true,
			Target: recipe.Target{MountDestination: ptr("/models")},
		}}
	}
	common, err := recipe.Parse(kind, []byte(`{"initialRevision":{`+variant+`"imageId":"`+e.image.String()+`",
		"resourceSlots":[`+memorySlots()+`]}}`))
	require.NoError(t, err)
	made, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "r-" + string(kind), Kind: kind, ScopeType: recipe.ScopePublic, Common: common, Inputs: inputs,
		Configurations: []recipe.Configuration{{Name: "h100", Order: 1, Condition: named(e.h100)}},
	})
	require.NoError(t, err)
	return made, id
}

func TestSuggestAsksTheUpdateOfTheKindOfTheRecipe(t *testing.T) {
	deployments, models := entity.DeploymentKind{}.Type(), modeldeployment.Kind{}.Type()
	cases := map[string]struct {
		kind    recipe.Kind
		granted entity.Type
		refused bool
	}{
		"a deployment with its own":       {kind: recipe.KindDeployment, granted: deployments},
		"a deployment with the other":     {kind: recipe.KindDeployment, granted: models, refused: true},
		"a model deployment with its own": {kind: recipe.KindModelDeployment, granted: models},
		"a model deployment with the other": {
			kind: recipe.KindModelDeployment, granted: deployments, refused: true,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.launcher(t)
			made, id := e.deployed(t, e.group(t, "h", e.h100, nil), c.kind)
			seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
				{On: c.granted, Perm: rbac.PermissionUpdate},
			}})
			got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, DeploymentID: &id})
			if c.refused {
				require.ErrorIs(t, err, errcode.Forbidden)
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, got.Suggested)
		})
	}
}

func TestSuggestForADeployment(t *testing.T) {
	for _, kind := range []recipe.Kind{recipe.KindDeployment, recipe.KindModelDeployment} {
		t.Run(string(kind), func(t *testing.T) {
			e := newEnv(t)
			e.launcher(t)
			h := e.group(t, "h", e.h100, nil)
			e.group(t, "unused", e.h100, nil)
			made, id := e.deployed(t, h, kind)
			in := recipe.SuggestInput{RecipeID: made.ID, DeploymentID: &id}

			_, err := e.store.Suggest(e.member, in)
			require.ErrorIs(t, err, errcode.Forbidden, "the create of the project is not the update of the deployment")
			seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
				{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
				{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate},
				{On: modeldeployment.Kind{}.Type(), Perm: rbac.PermissionUpdate},
			}})
			got, err := e.store.Suggest(e.member, in)
			require.NoError(t, err)
			require.Equal(t, []string{"h100 " + h.String()}, suggested(got))

			inProject := recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project}
			if kind == recipe.KindDeployment {
				got, err = e.store.Suggest(e.member, inProject)
				require.NoError(t, err)
				require.Len(t, got.Suggested, 2)
			}

			e.allow(t, h, "interactive", "batch")
			_, err = e.store.Suggest(e.member, in)
			require.ErrorIs(t, err, errcode.InvalidInput)
			require.ErrorContains(t, err, "the resource group does not allow inference sessions")
		})
	}
}
