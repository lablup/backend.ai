package app_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

const (
	componentURLName   = "BACKENDAI_COMPONENT_MAIN_DB_URL"
	componentTokenName = "BACKENDAI_COMPONENT_MAIN_DB_TOKEN"
)

func testSecrets(t *testing.T) *secret.Pool {
	t.Helper()
	pool, err := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{
			"v1": base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize))}},
	}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func testContents(t *testing.T) *workersession.ReplicaContents {
	t.Helper()
	contents, err := workersession.NewReplicaContents(workersession.NewReplicaSessions(), testSecrets(t))
	if err != nil {
		t.Fatal(err)
	}
	return contents
}

// dependent makes the deployment a component that depends on the component main-db, whose
// ingress has no address and for which no token is made yet.
type dependent struct {
	id, dependency, ingress, frontend uuid.UUID
}

func (e *envHarness) dependent(d deployed) dependent {
	e.t.Helper()
	target := e.newDeployed(deployment.StrategyRolling, `{}`, 1)
	ingress := e.scan(`INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id`, target.id)
	e.exec(`INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) VALUES ('deployment', $1, 8000, $2)`, target.id, ingress)
	gateway := e.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network) VALUES ($1, 'authenticated', 'internal') RETURNING id`, "g"+tail())
	frontend := e.scan(`INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state)
		VALUES ($1, $2, 'db', 443, 'pending') RETURNING id`, ingress, gateway)
	group := e.scan(`INSERT INTO deployment_groups (project_id, owner_id, name, state) VALUES ($1, $2, $3, 'ready') RETURNING id`, e.proj, e.owner, "g"+tail())
	from := e.scan(`INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
		VALUES ($1, 'web', 'deployment', $2, '{}', 'created') RETURNING id`, group, d.id)
	to := e.scan(`INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
		VALUES ($1, 'main-db', 'deployment', $2, '{}', 'created') RETURNING id`, group, target.id)
	dependency := e.scan(`INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id) VALUES ($1, $2) RETURNING id`, from, to)
	return dependent{id: d.id, dependency: dependency, ingress: ingress, frontend: frontend}
}

// rotate replaces the access token of the dependency, as the deployment group worker does.
func (e *envHarness) rotate(d dependent, token string) {
	e.t.Helper()
	col, err := secretcol.NewRowBound(testSecrets(e.t), schema.DeploymentGroupDependenciesToken)
	if err != nil {
		e.t.Fatal(err)
	}
	stored, err := col.EncryptFor(e.ctx, d.dependency, token)
	if err != nil {
		e.t.Fatal(err)
	}
	access := e.scan(`INSERT INTO ingress_access_tokens (ingress_id, token_hash) VALUES ($1, sha256($2::bytea)) RETURNING id`, d.ingress, []byte(token))
	e.exec(`UPDATE deployment_group_dependencies SET access_token_id = $2, token = $3 WHERE id = $1`, d.dependency, access, stored)
}

func (e *envHarness) lastApplied() container.ContainerSpec {
	e.t.Helper()
	if len(e.groups.applied) == 0 {
		e.t.Fatal("nothing was applied")
	}
	return e.groups.applied[len(e.groups.applied)-1].Revisions[0].Container
}

// kept is what the history and the marks hold.
func (e *envHarness) kept() string {
	return e.text(`SELECT COALESCE((SELECT string_agg(observed::text, '') FROM runtime_objects), '')
		|| COALESCE((SELECT string_agg(COALESCE(message, ''), '') FROM transition_history), '')`)
}

func (e *envHarness) reason(group uuid.UUID) string {
	return e.text(`SELECT COALESCE(string_agg(message, ''), '') FROM transition_history WHERE target_id = $1 AND result = 'failure'`, group)
}

func TestAReplicaGroupTakesTheAddressAndTheTokenOfItsDependencies(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	dep := e.dependent(d)
	waiting := func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 }

	// No token and no address.
	e.settle(false, waiting)
	// A token and no address.
	e.rotate(dep, "first-token")
	e.expire(d.group)
	e.rounds(3)
	if len(e.groups.applied) != 0 {
		t.Fatal("the group was applied without the values")
	}
	if got := e.reason(d.group); !strings.Contains(got, `"main-db"`) {
		t.Errorf("reason = %q, want it to name the component", got)
	}

	e.exec(`UPDATE ingress_frontends SET state = 'applied', url = 'https://db.example', updated_at = now() WHERE id = $1`, dep.frontend)
	e.expire(d.group)
	e.settle(false, func() bool { return len(e.groups.applied) > 0 })
	c := e.lastApplied()
	if c.SecretEnv[componentURLName] != "https://db.example" || c.SecretEnv[componentTokenName] != "first-token" {
		t.Error("the replica group does not have the address and the token")
	}
	if c.Env[componentURLName] != "" || c.Env[componentTokenName] != "" {
		t.Error("a value of a dependency is not a secret only")
	}
	calls := len(e.groups.applied)
	e.rounds(3)
	if len(e.groups.applied) != calls {
		t.Error("the same values were applied again")
	}

	// A new token is applied without waiting for the recheck.
	e.exec(`DELETE FROM ingress_access_tokens WHERE ingress_id = $1`, dep.ingress)
	e.rotate(dep, "second-token")
	e.settle(false, func() bool { return len(e.groups.applied) > calls })
	if e.lastApplied().SecretEnv[componentTokenName] != "second-token" {
		t.Error("the replica group does not have the new token")
	}
	for _, value := range []string{"first-token", "second-token", "https://db.example"} {
		if strings.Contains(e.kept(), value) {
			t.Errorf("%s is kept", value)
		}
	}
}

func TestAReplicaGroupWithATokenThatCannotBeReadIsNotApplied(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	dep := e.dependent(d)
	e.rotate(dep, "the-token")
	e.exec(`UPDATE ingress_frontends SET state = 'applied', url = 'https://db.example' WHERE id = $1`, dep.frontend)
	// The stored value of another row does not decrypt.
	e.exec(`UPDATE deployment_group_dependencies SET id = uuid_generate_v7() WHERE id = $1`, dep.dependency)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	if len(e.groups.applied) != 0 {
		t.Error("the group was applied")
	}
	if got := e.reason(d.group); !strings.Contains(got, `"main-db"`) || strings.Contains(got, "the-token") {
		t.Errorf("reason = %q, want it to name the component and not the token", got)
	}
}

// localMount mounts the `.local` vfolder of the project in the revision.
func (e *envHarness) localMount(revision uuid.UUID) (folder uuid.UUID) {
	e.t.Helper()
	volume := e.scan(`INSERT INTO storage_volumes (name) VALUES ($1) RETURNING id`, "v"+tail())
	folder = e.scan(`INSERT INTO vfolders (name, project_id, quota_scope_id, usage_mode, cloneable, default_mount_permission, storage_volume_id, relative_path, state)
		VALUES ('.local', $1, 'project:x', 'general', false, 'rw', $2, 'x/local', 'ready') RETURNING id`, e.proj, volume)
	e.exec(`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
		VALUES ($1, $2, '/home/work/.local', 'rw')`, revision, folder)
	return folder
}

func TestAReplicaGroupIsAppliedOnceItsUserDirectoryIsReady(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	folder := e.localMount(d.current)
	directory := func() string {
		return e.text(`SELECT COALESCE(min(state), '') FROM vfolder_user_directories WHERE vfolder_id = $1 AND user_id = $2`, folder, e.owner)
	}
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	if directory() != "creating" || len(e.groups.applied) != 0 {
		t.Fatalf("directory = %q, applies = %d, want creating and none", directory(), len(e.groups.applied))
	}

	set := func(state, code string) {
		e.exec(`UPDATE vfolder_user_directories SET state = $2, failure_code = NULLIF($3, '') WHERE vfolder_id = $1`, folder, state, code)
		e.expire(d.group)
	}
	// A failure is a reason of the wait: the reasons merge, and the directory is requested again
	// after the backoff alone.
	attempts := func() int {
		return e.count(`SELECT COALESCE(max(attempts), 0) FROM transition_history WHERE target_id = $1 AND result = 'failure'`, d.group)
	}
	for i := range 3 {
		before := attempts()
		e.exec(`UPDATE vfolder_user_directories SET state = 'failed', failure_code = 'quota_exceeded' WHERE vfolder_id = $1`, folder)
		e.exec(`UPDATE transition_history SET updated_at = now() + interval '1 hour' WHERE target_id = $1`, d.group)
		e.rounds(3)
		if directory() != "failed" {
			t.Fatalf("pass %d: directory = %q, want it kept within the backoff", i, directory())
		}
		e.expire(d.group)
		e.settle(false, func() bool { return directory() == "creating" })
		if attempts() <= before || !strings.Contains(e.reason(d.group), "quota_exceeded") {
			t.Fatalf("pass %d: attempts = %d after %d, reason = %q", i, attempts(), before, e.reason(d.group))
		}
		e.expire(d.group)
		e.settle(false, func() bool { return attempts() > before+1 })
	}
	if n := e.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND error_code <> $2`,
		d.group, deployment.CodeGroupWaiting); n != 0 {
		t.Errorf("%d failure rows of another code, want none", n)
	}

	set("ready", "")
	e.settle(false, func() bool { return len(e.groups.applied) > 0 })
	m := e.lastApplied().Mounts
	if len(m) != 1 || m[0].Kind != container.MountUserDirectory || m[0].VolumePath != "x/local" || m[0].Subpath != "" {
		t.Errorf("mounts = %+v, want the user directory of the vfolder", m)
	}
}

func TestAReplicaGroupWithAFinalDirectoryFailureKeepsIt(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	folder := e.localMount(d.current)
	e.exec(`INSERT INTO vfolder_user_directories (vfolder_id, user_id, state, failure_code) VALUES ($1, $2, 'failed', $3)`,
		folder, e.owner, storageproxy.CodeOwnerMismatch)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	e.expire(d.group)
	e.rounds(3)
	state := e.text(`SELECT state FROM vfolder_user_directories WHERE vfolder_id = $1`, folder)
	if state != "failed" || len(e.groups.applied) != 0 {
		t.Errorf("directory = %q, applies = %d, want failed and none", state, len(e.groups.applied))
	}
	if got := e.reason(d.group); !strings.Contains(got, storageproxy.CodeOwnerMismatch) {
		t.Errorf("reason = %q, want the code of the directory", got)
	}
}

// applied is a group of replicas applied with the values of its dependency.
func (e *envHarness) applied() (deployed, dependent) {
	e.t.Helper()
	d := e.fresh()
	dep := e.dependent(d)
	e.rotate(dep, "the-token")
	e.exec(`UPDATE ingress_frontends SET state = 'applied', url = 'https://db.example', updated_at = now() WHERE id = $1`, dep.frontend)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	return d, dep
}

func TestAnAppliedReplicaGroupIsScaledWhileAValueIsMissing(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d, dep := e.applied()
	e.exec(`UPDATE deployments SET replica_count = 5 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 5 })
	calls := len(e.groups.applied)

	e.exec(`UPDATE ingress_frontends SET url = NULL, updated_at = now() WHERE id = $1`, dep.frontend)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	// The backoff of the wait does not hold the number back.
	e.exec(`UPDATE transition_history SET updated_at = now() + interval '1 hour' WHERE target_id = $1`, d.group)
	e.exec(`UPDATE deployments SET replica_count = 1 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 1 })
	if len(e.groups.applied) != calls {
		t.Error("the content was applied without the address")
	}
	if got := e.reason(d.group); !strings.Contains(got, `"main-db"`) {
		t.Errorf("reason = %q, want it kept", got)
	}
}

func TestANewAddressAloneAppliesTheReplicaGroupAgain(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	// The deployment depended on has no image, so the apply of its group is refused and retried.
	e.retry = true
	d, dep := e.applied()
	calls := len(e.groups.applied)
	e.exec(`UPDATE ingress_frontends SET url = 'https://moved.example', updated_at = now() + interval '1 second' WHERE id = $1`, dep.frontend)
	e.settle(false, func() bool { return len(e.groups.applied) > calls })
	if e.lastApplied().SecretEnv[componentURLName] != "https://moved.example" {
		t.Error("the replica group does not have the new address")
	}
	// A recheck of the same values and number adds no history.
	const history = `SELECT (SELECT count(*) FROM runtime_observations WHERE target_id = $1)
		+ (SELECT count(*) FROM transition_history WHERE target_id = $1)`
	e.rounds(3)
	rows, calls := e.count(history, d.group), len(e.groups.applied)
	e.recheck(d.group)
	e.rounds(1)
	if n := e.count(history, d.group); len(e.groups.applied) != calls+1 || n != rows {
		t.Errorf("applies = %d after %d, history = %d after %d, want one apply and no row", len(e.groups.applied), calls, n, rows)
	}
}

func TestAFailedApplyOfDependencyValuesLogsNoToken(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)
	e := newEnvHarness(t, true)
	e.retry = true
	e.groups.err = errors.New("dial with the-token")
	d := e.fresh()
	dep := e.dependent(d)
	e.rotate(dep, "the-token")
	e.exec(`UPDATE ingress_frontends SET state = 'applied', url = 'https://db.example' WHERE id = $1`, dep.frontend)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupUnreached) > 0 })
	if strings.Contains(logs.String(), "the-token") || strings.Contains(e.kept(), "the-token") {
		t.Error("the token is in the log or the history")
	}
}

func TestAnAppliedReplicaGroupWithARefusedContentIsScaledDownAlone(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d, _ := e.applied()
	calls := len(e.groups.applied)
	e.exec(`UPDATE resource_groups SET is_active = false WHERE id = $1`, e.rg)
	e.exec(`UPDATE deployments SET replica_count = 2 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 2 })
	// Within the backoff of the refusal too, down to none.
	e.exec(`UPDATE transition_history SET updated_at = now() + interval '1 hour' WHERE target_id = $1`, d.group)
	e.exec(`UPDATE deployments SET replica_count = 0 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 0 })
	// A number that goes up is not set.
	e.exec(`UPDATE deployments SET replica_count = 4 WHERE id = $1`, d.id)
	e.expire(d.group)
	e.rounds(3)
	if e.number(d.group) != 0 || len(e.groups.applied) != calls {
		t.Errorf("number = %d, applies = %d after %d, want 0 and no apply", e.number(d.group), len(e.groups.applied), calls)
	}
	if e.failures(d.group, deployment.CodeGroupRefused) == 0 {
		t.Error("the refusal is not kept")
	}
}

func TestARefusedEarlierRevisionDoesNotBlockTheTarget(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.exec(`UPDATE deployments SET state = 'ready' WHERE id = $1`, d.id)
	e.exec(`UPDATE replica_groups SET state = 'ready', current_revision_id = $2, target_revision_id = NULL WHERE id = $1`, d.group, d.current)
	next := e.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	// The content of the earlier revision, with its slots; realSessions ran for it already.
	e.exec(`UPDATE deployment_revisions r SET (image_id, cluster_mode, cluster_size, content_complete, container_uid,
			container_main_gid, supplementary_gids, use_sudo, interpolation_delimiters, image_command, image_service_ports) =
		(SELECT image_id, cluster_mode, cluster_size, content_complete, container_uid, container_main_gid, supplementary_gids,
			use_sudo, interpolation_delimiters, image_command, image_service_ports FROM deployment_revisions WHERE id = $2)
		WHERE r.id = $1`, next, d.current)
	e.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, resource_slot_type_id, quantity FROM deployment_revision_resource_slots WHERE deployment_revision_id = $2`, next, d.current)
	// The rules refuse the earlier revision.
	e.exec(`UPDATE deployment_revisions SET cluster_size = 2 WHERE id = $1`, d.current)
	e.settle(false, func() bool {
		return len(e.groups.applied) > 0 && e.groups.applied[len(e.groups.applied)-1].Target.UUID() == next
	})
	last := e.groups.applied[len(e.groups.applied)-1]
	if len(last.Revisions) != 1 || last.Revisions[0].Revision.UUID() != next {
		t.Errorf("revisions = %d, want the target alone", len(last.Revisions))
	}
}

// While a value is missing the number goes up within the usage limits, and a refusal of both is
// one failure row of the wait with both reasons.
func TestAWaitingReplicaGroupIsScaledUpWithinTheUsageLimits(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d, dep := e.applied()
	e.limitCPU(6)
	calls := len(e.groups.applied)
	e.exec(`UPDATE ingress_frontends SET url = NULL, updated_at = now() WHERE id = $1`, dep.frontend)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	e.exec(`UPDATE deployments SET replica_count = 5, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 5 })
	if got := e.approved(d.group); got != 5 {
		t.Errorf("approved = %d, want 5", got)
	}

	const attempts = `SELECT COALESCE(max(attempts), 0) FROM transition_history WHERE target_id = $1 AND result = 'failure'`
	before := e.count(attempts, d.group)
	e.exec(`UPDATE deployments SET replica_count = 10, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.count(attempts, d.group) > before })
	e.expire(d.group)
	e.settle(false, func() bool { return e.count(attempts, d.group) > before+1 })
	rows := e.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure'`, d.group)
	if rows != 1 || e.failures(d.group, deployment.CodeGroupWaiting) != 1 {
		t.Errorf("failure rows = %d, want one of the wait", rows)
	}
	if got := e.reason(d.group); !strings.Contains(got, `"main-db"`) || !strings.Contains(got, "; ") {
		t.Errorf("reason = %q, want the missing value and the limit", got)
	}
	if e.number(d.group) != 5 || e.approved(d.group) != 5 || len(e.groups.applied) != calls {
		t.Errorf("number = %d, approved = %d, applies = %d after %d, want 5, 5 and no apply",
			e.number(d.group), e.approved(d.group), len(e.groups.applied), calls)
	}
}

// The surge left in the approval of a replacement that ended goes down with no call.
func TestTheSurgeOfAnEndedReplacementIsNotHeld(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d, dep := e.applied()
	calls := len(e.groups.applied)
	e.exec(`UPDATE ingress_frontends SET url = NULL, updated_at = now() WHERE id = $1`, dep.frontend)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupWaiting) > 0 })
	e.exec(`UPDATE replica_groups SET approved_replica_count = 5 WHERE id = $1`, d.group)
	e.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{approved_surge}', '2') WHERE target_id = $1 AND observed->'applied' IS NOT NULL`, d.group)
	e.settle(false, func() bool { return e.approved(d.group) == 3 })
	if e.number(d.group) != 3 || len(e.groups.applied) != calls {
		t.Errorf("number = %d, applies = %d after %d, want 3 and no apply", e.number(d.group), len(e.groups.applied), calls)
	}
}

// The revision the usage limits keep running cannot be made: its content is not applied and the
// number does not go up, with both reasons. A smaller number is still set.
func TestARefusedIncreaseWithAnUnmakeableAppliedRevisionKeepsTheNumber(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.limitCPU(3)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	calls := len(e.groups.applied)
	e.replace(d.id, d.group, d.current, 2)
	e.exec(`UPDATE deployment_revisions SET cluster_size = 2 WHERE id = $1`, d.current)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupLimit) > 0 })
	e.expire(d.group)
	e.rounds(3)
	if e.number(d.group) != 3 || e.approved(d.group) != 3 || len(e.groups.applied) != calls {
		t.Errorf("number = %d, approved = %d, applies = %d after %d, want 3, 3 and no apply",
			e.number(d.group), e.approved(d.group), len(e.groups.applied), calls)
	}
	if got := e.reason(d.group); !strings.Contains(got, "cluster") {
		t.Errorf("reason = %q, want that of the applied revision too", got)
	}
	// Two replicas of the new revision pass the limit too.
	e.exec(`UPDATE deployments SET replica_count = 2, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 2 })
	if e.approved(d.group) != 2 || len(e.groups.applied) != calls {
		t.Errorf("approved = %d, applies = %d after %d, want 2 and no apply", e.approved(d.group), len(e.groups.applied), calls)
	}
}
