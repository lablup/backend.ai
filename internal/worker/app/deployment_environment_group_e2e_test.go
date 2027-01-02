package app_test

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/container"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/worker/environment"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
	releasedreplicagroupjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedreplicagroup"
)

// envGroups is the memory runtime that keeps what was applied and can refuse or fail.
type envGroups struct {
	*fake.MemoryReplicaGroups
	applied []replicagroup.ReplicaGroupSpec
	// scales counts the calls of Scale.
	scales int
	reply  replicagroup.Reply
	err    error
	// reason is reported for every replica.
	reason string
}

func (g *envGroups) Observe(ctx context.Context, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	reports, err := g.MemoryReplicaGroups.Observe(ctx, groups)
	for _, r := range reports {
		for i := range r.Replicas {
			r.Replicas[i].Reason = g.reason
		}
	}
	return reports, err
}

func (g *envGroups) Apply(ctx context.Context, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	g.applied = append(g.applied, spec)
	if g.err != nil || g.reply.Rejected {
		return g.reply, g.err
	}
	return g.MemoryReplicaGroups.Apply(ctx, spec)
}

// envHarness is a harness whose resource group is on an environment that places its replicas.
type envHarness struct {
	*harness
	reg    *environment.Registry
	groups *envGroups
	job    *releasedreplicagroupjob.Job
	// addresses closes the addresses of the ended groups.
	addresses *releasedfrontendjob.Job
	env       entity.ExecutionEnvironmentID
	services  *fake.AppAddresses
}

func newEnvHarness(t *testing.T, places bool) *envHarness {
	t.Helper()
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 4}, environment.NewFakeEnvironment("default"), environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	sessions := workersession.NewReplicaSessions()
	h := newHarnessCollab(t, workerdeployment.Collaborators{Sessions: sessions, Contents: testContents(t), Environments: reg})
	id := h.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	h.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, h.rg, id)
	envID := entity.NewID[entity.ExecutionEnvironmentKind](id)
	group := entity.NewID[entity.ResourceGroupKind](h.rg)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{{
		ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: envID, Name: "env", Kind: executionenvironment.KindFake},
		ClusterGroupID:       &group,
	}}); err != nil {
		t.Fatal(err)
	}
	registered, ok := reg.Lookup(envID)
	if !ok {
		t.Fatal("the environment is not registered")
	}
	capabilities := executionenvironment.Capabilities{PlacesReplicas: places}
	e := &envHarness{harness: h, reg: reg, groups: &envGroups{MemoryReplicaGroups: fake.NewMemoryReplicaGroups(capabilities)}}
	fakeEnv := registered.Env.(*environment.FakeEnvironment)
	fakeEnv.SetReplicaGroups(e.groups, capabilities)
	e.env, e.services = envID, fakeEnv.AppAddress
	router := environment.NewReplicaGroupRouter(reg)
	machine, err := replicagroupmachine.New(h.store)
	if err != nil {
		t.Fatal(err)
	}
	if err := machine.RunEnvironments(h.store, router, replicagroupmachine.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := machine.RunReplacements(h.store); err != nil {
		t.Fatal(err)
	}
	h.steps[1] = func() { runMachine(h, machine) }
	e.job, err = releasedreplicagroupjob.New(releasedreplicagroupjob.Deps{
		Store: h.store, Groups: router, Runtimes: reg, Clock: reconcile.SystemClock{},
	}, releasedreplicagroupjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	released, err := workerreleasedfrontend.New(h.pool, h.wake)
	if err != nil {
		t.Fatal(err)
	}
	e.addresses, err = releasedfrontendjob.New(releasedfrontendjob.Deps{
		Store: released, Routes: environment.NewAppAddressRouter(reg), Runtimes: reg, Clock: reconcile.SystemClock{},
	}, releasedfrontendjob.Options{Grace: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// open gives the group the endpoint its address sends to.
func (e *envHarness) open(group uuid.UUID) {
	e.t.Helper()
	backend := entity.NewFieldID[ingressid.BackendKind](uuid.Must(uuid.NewV7()))
	reply, err := environment.NewAppAddressRouter(e.reg).ApplyEndpoint(e.ctx, &e.env, appaddress.Endpoint{
		Target: appaddress.EndpointTarget{Group: entity.NewID[replicagroup.ReplicaGroupKind](group)},
		Ports:  map[ingressid.BackendID]*int32{backend: nil},
	})
	if err != nil || reply.Rejected {
		e.t.Fatalf("apply the endpoint: %+v, %v", reply, err)
	}
}

// wantClosed runs the job that closes the addresses and checks that the group has no endpoint.
func (e *envHarness) wantClosed(group uuid.UUID) {
	e.t.Helper()
	if err := e.addresses.Once(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	if _, ok := e.services.Service(appaddress.Group{ID: group}); ok {
		e.t.Error("the endpoint of the group remains")
	}
}

// complete makes the revision one the worker can make a session or a replica group from.
func (e *envHarness) complete(revision uuid.UUID) {
	e.t.Helper()
	e.realSessions(revision)
	e.exec(`UPDATE deployment_revisions SET content_complete = true, container_uid = 5000, container_main_gid = 5001,
		supplementary_gids = '{5002}', use_sudo = true, interpolation_delimiters = '[]',
		image_command = '{/stored,run}', image_service_ports = 'stored:http:9000' WHERE id = $1`, revision)
}

// fresh is a pending deployment of three replicas with a complete revision.
func (e *envHarness) fresh() deployed {
	e.t.Helper()
	d := e.newDeployed(deployment.StrategyRolling, `{}`, 0)
	e.complete(d.current)
	return d
}

// number is the number of replicas the environment runs for the group, -1 when it has none.
func (e *envHarness) number(group uuid.UUID) int {
	e.t.Helper()
	reports, err := e.groups.Observe(e.ctx, []replicagroup.ReplicaGroupID{entity.NewID[replicagroup.ReplicaGroupKind](group)})
	if err != nil {
		e.t.Fatal(err)
	}
	if reports[0].Absent {
		return -1
	}
	return int(reports[0].Scale.Replicas)
}

func (e *envHarness) sessions(dep uuid.UUID) int {
	return e.count(`SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, dep)
}

func (e *envHarness) marks(group uuid.UUID) int {
	return e.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, group.String())
}

func (e *envHarness) failures(group uuid.UUID, code string) int {
	return e.count(`SELECT count(*) FROM transition_history WHERE target_type = 'replica_group' AND target_id = $1
		AND result = 'failure' AND phase = 'apply' AND error_code = $2`, group, code)
}

func (e *envHarness) rounds(n int) {
	for range n {
		e.round(false)
	}
}

func TestAnEnvironmentRunsTheReplicaGroupOfADeployment(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	if n := e.sessions(d.id) + e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, d.id); n != 0 {
		t.Errorf("%d replicas and sessions, want none", n)
	}
	calls := len(e.groups.applied)
	e.rounds(3)
	if len(e.groups.applied) != calls {
		t.Errorf("the same content was applied %d more times", len(e.groups.applied)-calls)
	}

	// Before the deployment is ready.
	e.exec(`UPDATE deployments SET replica_count = 5 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 5 })

	e.exec(`UPDATE deployments SET state = 'ready', replica_count = 2 WHERE id = $1`, d.id)
	e.exec(`UPDATE replica_groups SET state = 'ready', current_revision_id = $2, target_revision_id = NULL WHERE id = $1`, d.group, d.current)
	e.settle(false, func() bool { return e.number(d.group) == 2 })
	if n := e.sessions(d.id); n != 0 {
		t.Errorf("%d sessions, want none", n)
	}
}

func TestAReplicaGroupNoEnvironmentRunsKeepsItsReason(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		change string
		code   string
	}{
		"designated agents": {
			change: `INSERT INTO agent_deployment_relations (agent_id, deployment_id) SELECT uuid_generate_v7(), deployment_id FROM deployment_revisions WHERE id = $1`,
			code:   deployment.CodeGroupDesignatedAgents,
		},
		"cluster of two": {
			change: `UPDATE deployment_revisions SET cluster_size = 2 WHERE id = $1`,
			code:   deployment.CodeGroupCluster,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnvHarness(t, true)
			e.retry = true
			d := e.fresh()
			e.exec(tc.change, d.current)
			e.settle(false, func() bool { return e.failures(d.group, tc.code) > 0 })
			e.rounds(3)
			if len(e.groups.applied) != 0 || e.sessions(d.id) != 0 || e.marks(d.group) != 0 {
				t.Errorf("applies = %d, sessions = %d, marks = %d, want none", len(e.groups.applied), e.sessions(d.id), e.marks(d.group))
			}
		})
	}
}

// terminate ends the deployment as its termination request does.
func (e *envHarness) terminate(d deployed) {
	e.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, d.id)
}

// age moves the times of the mark of the group past the wait of the confirmation.
func (e *envHarness) age(group uuid.UUID) {
	e.exec(`UPDATE runtime_objects SET observed = observed
		|| jsonb_build_object('applying_at', now() - interval '1 hour')
		|| CASE WHEN observed ? 'delete_requested_at' THEN jsonb_build_object('delete_requested_at', now() - interval '1 hour') ELSE '{}'::jsonb END
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, group.String())
}

func (e *envHarness) pass() {
	e.t.Helper()
	if err := e.job.Once(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

// wantDeleted runs the passes of the deletion of an ended group: the first one leaves the mark,
// a late apply is deleted too by the confirmation.
func (e *envHarness) wantDeleted(group uuid.UUID) {
	e.t.Helper()
	late := e.groups.applied[len(e.groups.applied)-1]
	e.pass()
	if e.number(group) != -1 || e.marks(group) != 1 {
		e.t.Fatalf("after the first deletion: number = %d, marks = %d, want absent and marked", e.number(group), e.marks(group))
	}
	if _, err := e.groups.MemoryReplicaGroups.Apply(e.ctx, late); err != nil {
		e.t.Fatal(err)
	}
	e.pass()
	if e.number(group) == -1 || e.marks(group) != 1 {
		e.t.Fatal("the confirmation ran before its wait passed")
	}
	e.age(group)
	e.pass()
	if e.number(group) != -1 || e.marks(group) != 0 {
		e.t.Fatalf("after the confirmation: number = %d, marks = %d, want none", e.number(group), e.marks(group))
	}
}

func TestTheTerminationOfADeploymentDeletesItsReplicaGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.open(d.group)
	e.terminate(d)
	group := func() string { return e.text(`SELECT state FROM replica_groups WHERE id = $1`, d.group) }
	e.settle(false, func() bool { return group() == "terminating" })
	e.rounds(3)
	if group() != "terminating" {
		t.Fatalf("group = %s while the environment holds it", group())
	}
	e.wantDeleted(d.group)
	e.settle(false, func() bool { return group() == "terminated" })
	e.wantClosed(d.group)
}

func TestAForcedTerminationDeletesTheReplicaGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.open(d.group)
	// A force ends the groups in the transaction of the deployment.
	e.exec(`UPDATE deployments SET desired_state = 'terminated', state = 'terminated', terminated_at = now() WHERE id = $1`, d.id)
	e.exec(`UPDATE replica_groups SET state = 'terminated' WHERE id = $1`, d.group)
	e.wantDeleted(d.group)
	e.wantClosed(d.group)
}

func TestAMarkedGroupMakesNoSessionWhileItsEnvironmentIsNotRegistered(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	if err := e.reg.Sync(e.ctx, nil); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE deployments SET replica_count = 5 WHERE id = $1`, d.id)
	e.rounds(5)
	if n := e.sessions(d.id); n != 0 {
		t.Errorf("%d sessions, want none", n)
	}
	if e.failures(d.group, deployment.CodeGroupUnreached) == 0 {
		t.Error("the apply to the missing environment left no reason")
	}
}

func TestAGroupOfAnEnvironmentThatPlacesNoneKeepsTheSessionPath(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, false)
	d := e.fresh()
	e.settle(false, func() bool { return e.sessions(d.id) >= 3 })
	if len(e.groups.applied) != 0 || e.marks(d.group) != 0 {
		t.Errorf("applies = %d, marks = %d, want none", len(e.groups.applied), e.marks(d.group))
	}
}

func TestARefusedOrFailedApplyIsKeptWithoutSecretsAndBacksOff(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		reply replicagroup.Reply
		err   error
		code  string
	}{
		"rejected": {reply: replicagroup.Reply{Rejected: true, Code: "refused", Message: "no room"}, code: "refused"},
		"error":    {err: errors.New("dial with token=s3cret"), code: deployment.CodeGroupUnreached},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnvHarness(t, true)
			e.retry = true
			d := e.fresh()
			e.exec(`UPDATE deployment_revisions SET environ = '{"TOKEN":"s3cret"}' WHERE id = $1`, d.current)
			e.groups.reply, e.groups.err = tc.reply, tc.err
			e.settle(false, func() bool { return e.failures(d.group, tc.code) > 0 })
			calls := len(e.groups.applied)
			e.round(false)
			if len(e.groups.applied) != calls {
				t.Error("the apply was retried within its backoff")
			}
			kept := e.text(`SELECT COALESCE((SELECT string_agg(observed::text, '') FROM runtime_objects), '')
				|| COALESCE((SELECT string_agg(COALESCE(message, ''), '') FROM transition_history), '')`)
			if strings.Contains(kept, "s3cret") {
				t.Error("a secret is kept")
			}
		})
	}
}

func TestTheContentOfAReplicaGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	folder := e.scan(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('data', $1, '/data', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, e.proj)
	e.exec(`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission) VALUES ($1, $2, '/data', 'rw')`, d.current, folder)
	e.exec(`INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol) VALUES ($1, 0, 8000, 'http')`, d.current)
	e.exec(`UPDATE deployment_revisions SET environ = '{"TOKEN":"s3cret"}', cuda_devices = 2, health_check_port = 8000, health_check_path = '/health',
		health_check_interval = 5, health_check_max_retries = 3, health_check_initial_delay = 1, health_check_max_wait_time = 2,
		health_check_expected_status_code = 200 WHERE id = $1`, d.current)
	cuda := e.scan(`INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cuda.mem', 'bytes') ON CONFLICT (slot_name) DO UPDATE SET slot_name = excluded.slot_name RETURNING id`)
	e.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES ($1, $2, 0)`, d.current, cuda)
	agent := e.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('gpu', $1, '1', 'x86_64') RETURNING id`, e.rg)
	e.exec(`INSERT INTO agent_devices (agent_id, driver, pool, device_name, memory, shareable) VALUES ($1, 'gpu.nvidia.com', 'p', 'a', 80, false)`, agent)

	e.exec(`UPDATE deployment_revisions SET resource_opts = '{"shmem":67108864}' WHERE id = $1`, d.current)

	e.settle(false, func() bool { return len(e.groups.applied) > 0 })
	c := e.groups.applied[0].Revisions[0].Container
	name := e.text(`SELECT i.name FROM images i JOIN deployment_revisions v ON v.image_id = i.id WHERE v.id = $1`, d.current)
	if c.Image.Name != name || c.Image.Architecture != "x86_64" || c.Image.Registry == nil {
		t.Errorf("image = %+v", c.Image)
	}
	if !slices.Equal(c.Start.ImageCommand, []string{"/stored", "run"}) || c.Start.Script != "" {
		t.Errorf("start = %+v", c.Start)
	}
	if u := c.User; u.UID == nil || *u.UID != 5000 || u.GID == nil || *u.GID != 5001 || !slices.Equal(u.Groups, []int32{5002}) || !u.Sudo {
		t.Errorf("user = %+v", c.User)
	}
	if !slices.ContainsFunc(c.Apps, func(a container.App) bool { return a.Name == "stored" && a.Port == 9000 && a.Protocol == "http" }) {
		t.Errorf("apps = %+v", c.Apps)
	}
	for slot, quantity := range map[string]int64{"cpu": 1, "mem": 1 << 30} {
		if !slices.ContainsFunc(c.Resources, func(r container.Resource) bool {
			got, ok := new(big.Rat).SetString(r.Quantity)
			return r.SlotName == slot && ok && got.Cmp(big.NewRat(quantity, 1)) == 0
		}) {
			t.Errorf("resources = %+v, want %d of %s", c.Resources, quantity, slot)
		}
	}
	if c.SharedMem != 64<<20 {
		t.Errorf("shared memory = %d", c.SharedMem)
	}
	if c.SecretEnv["TOKEN"] != "s3cret" || c.Env["TOKEN"] != "" {
		t.Error("the environment variable of the user is not a secret only")
	}
	if len(c.Mounts) != 1 || c.Mounts[0].Destination != "/data" {
		t.Errorf("mounts = %+v", c.Mounts)
	}
	if c.Devices == nil || c.Devices.Count != 2 || c.Devices.MemoryBytes != 80 {
		t.Errorf("devices = %+v, want 2 of 80 bytes", c.Devices)
	}
	if c.Health == nil || c.Health.Port != 8000 || c.Health.Path != "/health" {
		t.Errorf("health = %+v", c.Health)
	}
	if len(c.Ports) == 0 || c.Ports[0] != 8000 {
		t.Errorf("ports = %v", c.Ports)
	}
	if c.Owner.User == nil || c.Owner.User.UUID() != e.owner || c.Owner.Project.UUID() != e.proj || c.Owner.Domain.UUID() != e.domain {
		t.Errorf("owner = %+v", c.Owner)
	}
}

func TestAReplicaGroupThatDependsOnAnotherDeploymentWaits(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.exec(`WITH c AS (INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
			VALUES (uuid_generate_v7(), 'a', 'deployment', $1, '{}', 'created') RETURNING id)
		INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
		SELECT c.id, uuid_generate_v7(), uuid_generate_v7() FROM c`, d.id)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	if len(e.groups.applied) != 0 {
		t.Error("the group was applied")
	}
}

// A group whose deletion keeps failing goes behind the others, so that it does not fill every
// batch.
func TestAFailedDeletionDoesNotHoldBackTheNextGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	first, second := e.fresh(), e.newDeployed(deployment.StrategyRolling, `{}`, 0)
	e.exec(`UPDATE deployment_revisions r SET (image_id, cluster_mode, cluster_size, content_complete, container_uid,
			container_main_gid, supplementary_gids, use_sudo, interpolation_delimiters, image_command, image_service_ports) =
		(SELECT image_id, cluster_mode, cluster_size, content_complete, container_uid, container_main_gid, supplementary_gids,
			use_sudo, interpolation_delimiters, image_command, image_service_ports FROM deployment_revisions WHERE id = $2)
		WHERE r.id = $1`, second.current, first.current)
	e.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, resource_slot_type_id, quantity FROM deployment_revision_resource_slots WHERE deployment_revision_id = $2`, second.current, first.current)
	e.settle(false, func() bool { return e.number(first.group) == 3 && e.number(second.group) == 3 })
	e.exec(`UPDATE replica_groups SET state = 'terminated' WHERE id IN ($1, $2)`, first.group, second.group)

	next := func() deployment.DueGroupDeletion {
		t.Helper()
		due, err := e.store.DueGroupDeletions(e.ctx, time.Hour, 1)
		if err != nil || len(due) != 1 {
			t.Fatalf("due = %v, %v, want one", due, err)
		}
		return due[0]
	}
	failed := next()
	if err := e.store.RecordGroupDeletion(e.ctx, failed, deployment.GroupDeletionFailed); err != nil {
		t.Fatal(err)
	}
	if got := next(); got.ID == failed.ID {
		t.Errorf("the batch holds the failed group %s again", got.ID)
	}
}

func TestAReplicaGroupThatNeedsTheDirectoryOfTheOwnerWaits(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	// The .local folder of a project that is not personal is the directory of each user.
	folder := e.scan(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('.local', $1, '/local', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, e.proj)
	e.exec(`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
		VALUES ($1, $2, '/home/work/.local', 'rw')`, d.current, folder)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	if len(e.groups.applied) != 0 {
		t.Error("the group was applied")
	}
}

func TestTheMarkOfADeletedEnvironmentIsDropped(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return len(e.groups.applied) > 0 })
	e.exec(`UPDATE resource_groups SET execution_environment_id = NULL WHERE id = $1`, e.rg)
	e.exec(`DELETE FROM execution_environments WHERE id = $1`, e.env.UUID())
	if err := e.job.Once(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.marks(d.group) != 0 {
		t.Error("the mark of the group remains")
	}
}

func TestARecheckOfTheSameContentAddsNoObservationOfTheGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.rounds(3)
	const observations = `SELECT count(*) FROM runtime_observations WHERE target_id = $1`
	rows, calls := e.count(observations, d.group), len(e.groups.applied)
	e.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{applied,at}', to_jsonb(now() - interval '1 hour'))
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, d.group.String())
	e.rounds(3)
	if len(e.groups.applied) == calls {
		t.Fatal("the group was not applied again")
	}
	if n := e.count(observations, d.group); n != rows {
		t.Errorf("%d observations after the recheck, want %d", n, rows)
	}
}

func TestARefusedOrFailedRecheckIsKeptAndAppliedAgainAfterItsBackoff(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		reply replicagroup.Reply
		err   error
		code  string
	}{
		"rejected": {reply: replicagroup.Reply{Rejected: true, Code: "refused", Message: "no room"}, code: "refused"},
		"error":    {err: errors.New("unreachable"), code: deployment.CodeGroupUnreached},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnvHarness(t, true)
			e.retry = true
			d := e.fresh()
			e.settle(false, func() bool { return e.number(d.group) == 3 })
			e.rounds(3)
			e.groups.reply, e.groups.err = tc.reply, tc.err
			e.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{applied,at}', to_jsonb(now() - interval '1 hour'))
				WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, d.group.String())
			e.settle(false, func() bool { return e.failures(d.group, tc.code) > 0 })
			calls := len(e.groups.applied)
			e.round(false)
			if len(e.groups.applied) != calls {
				t.Error("the recheck was retried within its backoff")
			}
			e.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1`, d.group)
			e.round(false)
			if len(e.groups.applied) == calls {
				t.Error("the recheck was not retried after its backoff")
			}
		})
	}
}
