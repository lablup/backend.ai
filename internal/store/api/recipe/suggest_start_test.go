package recipestore_test

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// public is a public recipe of the kind with one configuration on the H100.
func (e *env) public(t *testing.T, kind recipe.Kind, common string) recipe.Recipe {
	t.Helper()
	return e.configured(t, kind, common, named(e.h100))
}

// cpuOnly is a public recipe of the kind with one configuration on the CPU.
func (e *env) cpuOnly(t *testing.T, kind recipe.Kind, common string) recipe.Recipe {
	t.Helper()
	return e.configured(t, kind, common, recipe.DeviceCondition{Type: recipe.ConditionCPU})
}

func (e *env) configured(t *testing.T, kind recipe.Kind, common string, condition recipe.DeviceCondition) recipe.Recipe {
	t.Helper()
	parsed, err := recipe.Parse(kind, []byte(common))
	require.NoError(t, err)
	made, err := e.store.Create(e.admin, recipe.CreateInput{
		Name: "r-" + uuid.Must(uuid.NewV7()).String(), Kind: kind, ScopeType: recipe.ScopePublic, Common: parsed,
		Configurations: []recipe.Configuration{{Name: "h100", Order: 1, Condition: condition}},
	})
	require.NoError(t, err)
	return made
}

// session is a public session recipe of the image asking the resources.
func (e *env) session(t *testing.T, resources string) recipe.Recipe {
	t.Helper()
	return e.public(t, recipe.KindSession, `{"imageId":"`+e.image.String()+`","resources":[`+resources+`]}`)
}

// deployer is the launcher that creates deployments too.
func (e *env) deployer(t *testing.T) {
	t.Helper()
	e.launcher(t)
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionCreate},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate},
	}})
}

// holding is a running session of the member in the group that holds the whole devices of its
// agent.
func (e *env) holding(t *testing.T, group entity.ResourceGroupID, devices int) {
	t.Helper()
	const memory = int64(80) << 30
	session := e.scan(t, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state,
			agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, $3, 'running', 'strict', '{}', 'running', now(), now())
		RETURNING id`, group, e.project, e.user)
	kernelGroup := e.scan(t, `INSERT INTO kernel_groups (session_id, role, replica_count, image_id, image_name, architecture, cuda_devices)
		VALUES ($1, 'main', 1, $2, 'img', 'x86_64', $3) RETURNING id`, session, e.image, devices)
	agent := e.scan(t, `SELECT id FROM agents WHERE resource_group_id = $1`, group)
	model := e.scan(t, `SELECT device_model_id FROM agent_devices WHERE agent_id = $1 LIMIT 1`, agent)
	kernel := e.scan(t, `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state,
			state_changed_at, updated_at, agent_id, device_model_id, device_memory)
		VALUES ($1, $2, 0, 0, 'main1', 'running', now(), now(), $3, $4, $5) RETURNING id`, session, kernelGroup, agent, model, memory)
	held := memory * int64(devices)
	e.exec(t, `INSERT INTO resource_allocations (kernel_id, requested, used, resource_slot_type_id)
		SELECT $1, $2, $2, id FROM resource_slot_types WHERE slot_name = 'cuda.mem'`, kernel, held)
	e.exec(t, `UPDATE agent_resources SET used = $2 WHERE agent_id = $1
		AND resource_slot_type_id = (SELECT id FROM resource_slot_types WHERE slot_name = 'cuda.mem')`, agent, held)
}

// policy is a new resource policy with the limit of concurrent sessions and of containers per
// session, nil for none.
func (e *env) policy(t *testing.T, sessions, containers *int32) entity.ResourcePolicyID {
	t.Helper()
	id := seed.NewResourcePolicy(t, e.pool, seed.ResourcePolicy{})
	e.exec(t, `UPDATE resource_policies SET max_concurrent_sessions = $2, max_containers_per_session = $3 WHERE id = $1`,
		id, sessions, containers)
	return id
}

func (e *env) userPolicy(t *testing.T, policy entity.ResourcePolicyID) {
	t.Helper()
	e.exec(t, `UPDATE users SET resource_policy_id = $2 WHERE id = $1`, e.user, policy)
}

// profile gives the group a session profile with the image and the slots.
func (e *env) profile(t *testing.T, group entity.ResourceGroupID, cpu int) {
	t.Helper()
	id := e.scan(t, `INSERT INTO session_profiles (name, kernel_image_id) VALUES (gen_random_uuid()::text, $1) RETURNING id`, e.image)
	e.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
		SELECT $1, id, CASE slot_name WHEN 'cpu' THEN $2::numeric ELSE 1073741824 END
		FROM resource_slot_types WHERE slot_name IN ('cpu', 'mem')`, id, cpu)
	e.exec(t, `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, group, id)
}

// reasons are the reason types of the only exclusion.
func reasons(t *testing.T, got recipe.SuggestResult) []recipe.ExclusionType {
	t.Helper()
	require.Empty(t, got.Suggested)
	require.Len(t, got.Excluded, 1)
	var out []recipe.ExclusionType
	for _, r := range got.Excluded[0].Reasons {
		out = append(out, r.Type)
	}
	return out
}

// waits are the waits of the only suggestion.
func waits(t *testing.T, got recipe.SuggestResult) []recipe.WaitType {
	t.Helper()
	require.Len(t, got.Suggested, 1, "excluded: %+v", got.Excluded)
	return got.Suggested[0].Waits
}

func TestSuggestBoundsALargeWorkload(t *testing.T) {
	const large = math.MaxInt32
	e := newEnv(t)
	e.deployer(t)
	h := e.group(t, "h", e.h100, nil)
	deploymentOf := func(t *testing.T, replicas, size int32) recipe.Recipe {
		return e.public(t, recipe.KindDeployment, fmt.Sprintf(`{"replicaCount":%d,"initialRevision":{"imageId":"%s",
			"clusterSize":%d,"resourceSlots":[%s]}}`, replicas, e.image, size, slots("1")))
	}
	bounded := func(t *testing.T, in recipe.SuggestInput) recipe.SuggestResult {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		got, err := e.store.Suggest(e.member, in)
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		require.Less(t, elapsed, time.Second)
		require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(16<<20))
		return got
	}
	t.Run("cluster size and replica count", func(t *testing.T) {
		made := deploymentOf(t, large, large)
		got := bounded(t, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
		require.Equal(t, []recipe.ExclusionType{recipe.ExcludedOverLimit}, reasons(t, got))
	})
	t.Run("replica count", func(t *testing.T) {
		made := deploymentOf(t, large, 1)
		got := bounded(t, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
		require.Equal(t, []recipe.WaitType{recipe.WaitResources}, waits(t, got))
	})
	t.Run("desired replica count of the deployment", func(t *testing.T) {
		made, id := e.deployed(t, h, recipe.KindDeployment)
		e.exec(t, `UPDATE deployments SET replica_count = $2, desired_replica_count = $2 WHERE id = $1`, id, int32(large))
		got := bounded(t, recipe.SuggestInput{RecipeID: made.ID, DeploymentID: &id})
		require.Equal(t, []recipe.WaitType{recipe.WaitResources}, waits(t, got))
	})
}

func TestSuggestCountsTheSessionsOfAPolicy(t *testing.T) {
	e := newEnv(t)
	e.deployer(t)
	h := e.group(t, "h", e.h100, nil)
	other := e.group(t, "other", e.a100, nil)
	made := e.session(t, slots("1"))
	one, two := int32(1), int32(2)

	e.userPolicy(t, e.policy(t, &one, nil))
	require.Empty(t, waits(t, e.suggest(t, made)))
	e.holding(t, other, 1)
	require.Equal(t, []recipe.WaitType{recipe.WaitLimit}, waits(t, e.suggest(t, made)), "a session of another group counts")

	// The policy of an assignment counts the sessions of its group only.
	e.userPolicy(t, e.policy(t, nil, nil))
	e.exec(t, `INSERT INTO project_resource_group_assignments (project_id, resource_group_id, resource_policy_id) VALUES ($1, $2, $3)`,
		e.project, h, e.policy(t, &one, nil))
	require.Empty(t, waits(t, e.suggest(t, made)))
	e.holding(t, h, 1)
	require.Equal(t, []recipe.WaitType{recipe.WaitLimit}, waits(t, e.suggest(t, made)))

	e.userPolicy(t, e.policy(t, &two, nil))
	deployed := e.public(t, recipe.KindDeployment, `{"replicaCount":3,"initialRevision":{"imageId":"`+e.image.String()+`",
		"resourceSlots":[`+slots("1")+`]}}`)
	got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: deployed.ID, ProjectID: &e.project})
	require.NoError(t, err)
	require.Empty(t, got.Suggested)
	require.True(t, slices.ContainsFunc(got.Excluded, func(x recipe.Exclusion) bool {
		return x.ResourceGroupID == h && len(x.Reasons) == 1 && x.Reasons[0].Type == recipe.ExcludedOverLimit
	}), "more replicas than the limit itself: %+v", got.Excluded)
}

func TestSuggestCountsWhatSessionsHold(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	h := e.group(t, "h", e.h100, nil)
	made := e.session(t, slots("1"))
	policy := e.policy(t, nil, nil)
	e.exec(t, `INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity)
		SELECT $1, id, 'total', $2 FROM resource_slot_types WHERE slot_name = 'cuda.mem'`, policy, int64(160)<<30)
	e.userPolicy(t, policy)
	require.Empty(t, waits(t, e.suggest(t, made)))

	e.holding(t, h, 1)
	require.Empty(t, waits(t, e.suggest(t, made)), "one device is free and the limit has room for it")
	e.holding(t, h, 1)
	require.Equal(t, []recipe.WaitType{recipe.WaitResources, recipe.WaitLimit}, waits(t, e.suggest(t, made)))
}

func TestSuggestPlacesTheKernelsOfAMultiNodeClusterOneByOne(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	cluster := func(devices string) recipe.Recipe {
		return e.public(t, recipe.KindSession, `{"imageId":"`+e.image.String()+`","clusterMode":"MULTI_NODE","clusterSize":4,
			"resources":[`+slots(devices)+`]}`)
	}
	require.Equal(t, []recipe.WaitType{recipe.WaitResources}, waits(t, e.suggest(t, cluster("1"))))
	require.Equal(t, []recipe.ExclusionType{recipe.ExcludedOverNode}, reasons(t, e.suggest(t, cluster("3"))))
}

func TestSuggestWaitsWhenNoNodeCompares(t *testing.T) {
	cases := map[string]struct {
		sql string
		cpu bool
	}{
		"no node":            {sql: `DELETE FROM agent_resources; DELETE FROM agent_devices; DELETE FROM agents`, cpu: true},
		"every node offline": {sql: `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_type = 'agent'`},
		"not schedulable":    {sql: `UPDATE agents SET schedulable = false`},
		"other architecture": {sql: `UPDATE agents SET architecture = 'aarch64'`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.launcher(t)
			e.group(t, "h", e.h100, nil)
			made := e.session(t, slots("1"))
			if c.cpu {
				made = e.cpuOnly(t, recipe.KindSession, `{"imageId":"`+e.image.String()+`",
					"resources":[{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1073741824"}]}`)
			}
			e.exec(t, c.sql)
			require.Equal(t, []recipe.WaitType{recipe.WaitResources}, waits(t, e.suggest(t, made)))
		})
	}
}

func TestSuggestPutsTheDefaultGroupFirst(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	a, z := e.group(t, "a", e.h100, nil), e.group(t, "z", e.h100, nil)
	e.exec(t, `UPDATE resource_groups SET is_default = true WHERE id = $1`, z)
	got := e.suggest(t, e.session(t, slots("1")))
	require.Equal(t, []string{"h100 " + z.String(), "h100 " + a.String()}, suggested(got))
}

func TestSuggestFillsOnlyTheSlotsOfADeploymentFromTheProfile(t *testing.T) {
	e := newEnv(t)
	e.deployer(t)
	h := e.group(t, "h", e.h100, nil)
	e.profile(t, h, 1000)
	suggest := func(made recipe.Recipe) recipe.SuggestResult {
		got, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
		require.NoError(t, err)
		return got
	}
	require.Equal(t, []recipe.ExclusionType{recipe.ExcludedOverNode},
		reasons(t, suggest(e.cpuOnly(t, recipe.KindDeployment, `{"initialRevision":{"imageId":"`+e.image.String()+`"}}`))),
		"the CPUs of the profile")
	require.Equal(t, []recipe.ExclusionType{recipe.ExcludedImage},
		reasons(t, suggest(e.public(t, recipe.KindDeployment, `{"initialRevision":{"resourceSlots":[`+slots("1")+`]}}`))),
		"the image of the profile is not taken")
}

func TestSuggestLeavesOutWhatNoCreateTakes(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	gpu := `{"slotName":"cuda.device","quantity":"1"}`
	t.Run("a required slot is missing", func(t *testing.T) {
		require.Empty(t, e.suggest(t, e.session(t, gpu)).Suggestions)
	})
	t.Run("no resources and no profile", func(t *testing.T) {
		require.Empty(t, e.suggest(t, e.cpuOnly(t, recipe.KindSession, `{"imageId":"`+e.image.String()+`"}`)).Suggestions)
	})
	t.Run("a disabled slot", func(t *testing.T) {
		e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('fpga', 'count')`)
		made := e.session(t, slots("1")+`,{"slotName":"fpga","quantity":"1"}`)
		e.exec(t, `UPDATE resource_slot_types SET enabled = false WHERE slot_name = 'fpga'`)
		require.Empty(t, e.suggest(t, made).Suggestions)
	})
	t.Run("more containers than the policy allows", func(t *testing.T) {
		one := int32(1)
		e.userPolicy(t, e.policy(t, nil, &one))
		made := e.public(t, recipe.KindSession, `{"imageId":"`+e.image.String()+`","clusterSize":2,"resources":[`+slots("1")+`]}`)
		require.Equal(t, []recipe.ExclusionType{recipe.ExcludedOverLimit}, reasons(t, e.suggest(t, made)))
	})
}

func TestSuggestDoesNotPlaceAnExcludedCombination(t *testing.T) {
	e := newEnv(t)
	e.launcher(t)
	e.group(t, "h", e.h100, nil)
	made := e.session(t, slots("3"))
	e.exec(t, `INSERT INTO recipe_device_supports (revision_id, device_model_id, status, reason)
		VALUES ($1, $2, 'unsupported', 'no kernel')`, made.Revision.ID, e.h100.UUID())
	require.Equal(t, []recipe.ExclusionType{recipe.ExcludedUnsupported}, reasons(t, e.suggest(t, made)))
}

func TestSuggestRefusesWhatTheCreateRefuses(t *testing.T) {
	e := newEnv(t)
	e.deployer(t)
	h := e.group(t, "h", e.h100, nil)
	made, id := e.deployed(t, h, recipe.KindDeployment)
	session := e.session(t, slots("1"))

	e.exec(t, `UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, id)
	_, err := e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, DeploymentID: &id})
	require.ErrorIs(t, err, errcode.Conflict)
	require.ErrorContains(t, err, "the termination of the deployment is requested")

	e.exec(t, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, e.project)
	_, err = e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: made.ID, ProjectID: &e.project})
	require.ErrorIs(t, err, errcode.Conflict)
	require.ErrorContains(t, err, "the project is not ready")
	_, err = e.store.Suggest(e.member, recipe.SuggestInput{RecipeID: session.ID, ProjectID: &e.project})
	require.ErrorIs(t, err, errcode.InvalidInput)
	require.ErrorContains(t, err, "the project is not ready")
}
