package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerrevisioncontent "github.com/lablup/backend.ai/internal/store/worker/revisioncontent"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	revisioncontentjob "github.com/lablup/backend.ai/internal/worker/periodic/revisioncontent"
)

// incomplete is a pending deployment whose target revision has no content yet, as one made from
// a component spec without the completion mark, with a session profile on its project.
func (h *harness) incomplete() (deployed, uuid.UUID) {
	h.t.Helper()
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.realSessions(d.current)
	h.exec(`UPDATE deployment_revisions SET content_complete = false WHERE id = $1`, d.current)
	h.exec(`UPDATE storage_policies SET permissions = '{mount-in-session}'
		WHERE id = (SELECT storage_policy_id FROM users WHERE id = $1)`, h.owner)
	profile := h.scan(`INSERT INTO session_profiles (name, container_uid, kernel_environ)
		VALUES ('sp-'||gen_random_uuid()::text, 5000, '{"FROM":"profile"}') RETURNING id`)
	h.exec(`UPDATE projects SET session_profile_id = $2 WHERE id = $1`, h.proj, profile)
	return d, profile
}

// folder makes a vfolder of the project and mounts it in the profile. The owner of the
// deployment holds perm on it through a role of its own scope, none when perm is 0.
func (h *harness) folder(profile uuid.UUID, destination, permission string, perm rbac.Permission) uuid.UUID {
	h.t.Helper()
	id := h.scan(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('f-'||gen_random_uuid()::text, $1, '/mnt/f', 'user:x', 'general', false, 'rw', 'ready') RETURNING id`, h.proj)
	h.exec(`INSERT INTO session_profile_mounts (session_profile_id, vfolder_id, mount_destination, mount_permission)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''))`, profile, id, destination, permission)
	if perm == 0 {
		return id
	}
	owner := entity.NewID[entity.UserKind](h.owner).Runtime()
	err := pgx.BeginFunc(h.ctx, h.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(h.ctx, tx, entity.NewID[entity.VFolderKind](id).Runtime(), []entity.RuntimeID{owner})
	})
	if err != nil {
		h.t.Fatal(err)
	}
	role := h.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id, auto_assign)
		VALUES ('r-'||gen_random_uuid()::text, 'custom', 'ready', 'user', $1, false) RETURNING id`, h.owner)
	h.exec(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'vfolder', $2, true)`, role, int16(perm))
	h.exec(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, h.owner, role)
	return id
}

// deploying runs rounds until the deployment is deploying. The Step that moves it there sets
// state_changed_at, so a test moves that time back only afterwards.
func (h *harness) deploying(id uuid.UUID) {
	h.t.Helper()
	h.settle(false, func() bool { return h.depState(id) == "deploying" })
}

func (h *harness) complete() {
	h.t.Helper()
	store, err := workerrevisioncontent.New(h.pool)
	if err != nil {
		h.t.Fatal(err)
	}
	job, err := revisioncontentjob.New(store, revisioncontentjob.Options{}, reconcile.SystemClock{})
	if err != nil {
		h.t.Fatal(err)
	}
	if err := job.Once(h.ctx); err != nil {
		h.t.Fatal(err)
	}
}

// A revision without content gets no replica and its deploying timeout does not run. The job
// completes it from the profile, leaving out the mounts the owner may not make, and the
// replicas are made of it.
func TestAnIncompleteRevisionIsCompletedAndServed(t *testing.T) {
	t.Parallel()
	h := newHarnessWith(t, workersession.NewReplicaSessions())
	d, profile := h.incomplete()
	kept := h.folder(profile, "", "", rbac.PermissionRead)
	none := h.folder(profile, "", "none", rbac.PermissionRead)
	unreadable := h.folder(profile, "", "", 0)
	readOnly := h.folder(profile, "", "rw", rbac.PermissionRead)

	replicas := `SELECT count(*) FROM replicas WHERE deployment_id = $1`
	for range 5 {
		h.round(false)
	}
	h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 day' WHERE id = $1`, d.id)
	for range 5 {
		h.round(false)
	}
	if n := h.count(replicas, d.id); n != 0 {
		t.Fatalf("%d replicas of an incomplete revision, want none", n)
	}
	if s := h.depState(d.id); s != "deploying" {
		t.Fatalf("deployment = %s, want deploying", s)
	}

	h.complete()
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE id = $1 AND content_complete AND container_uid = 5000
		AND environ::jsonb = '{"FROM":"profile"}'::jsonb`, d.current); n != 1 {
		t.Error("the revision does not hold the content of the profile")
	}
	if n := h.count(`SELECT count(*) FROM deployment_revision_mounts WHERE deployment_revision_id = $1`, d.current); n != 1 {
		t.Errorf("%d mounts, want only the readable one", n)
	}
	if n := h.count(`SELECT count(*) FROM deployment_revision_mounts WHERE deployment_revision_id = $1 AND vfolder_id = $2
		AND mount_permission = 'ro'`, d.current, kept); n != 1 {
		t.Error("the readable vfolder is not mounted read only")
	}
	omitted := `SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase LIKE 'complete_content:%' AND result = 'success'
		AND message LIKE '%' || $2::text || '%' AND message LIKE '%' || $3::text || '%'`
	if n := h.count(omitted, d.id, unreadable.String(), readOnly.String()); n != 1 {
		t.Error("the history does not name the vfolders left out")
	}
	if n := h.count(omitted, d.id, none.String(), none.String()); n != 1 {
		t.Error("the history does not name the mount of the permission none")
	}
	if n := h.count(`SELECT count(*) FROM deployments WHERE id = $1 AND state_changed_at > now() - interval '1 hour'`, d.id); n != 1 {
		t.Error("the deploying timeout did not restart")
	}

	sessions := `SELECT count(*) FROM sessions s JOIN replicas r ON r.id = s.replica_id JOIN kernel_groups g ON g.session_id = s.id
		JOIN kernels k ON k.kernel_group_id = g.id WHERE r.deployment_id = $1 AND k.uid = 5000`
	h.settle(false, func() bool { return h.count(sessions, d.id) > 0 })
}

// A revision whose values cannot be stored stays incomplete, and one history row holds why
// however often it is tried.
func TestARevisionThatCannotBeCompletedKeepsItsReason(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, profile := h.incomplete()
	h.folder(profile, "/data", "", rbac.PermissionRead)
	h.folder(profile, "/data", "", rbac.PermissionRead)

	h.complete()
	h.complete()
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE id = $1 AND NOT content_complete`, d.current); n != 1 {
		t.Error("the revision is complete")
	}
	failure := `SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase LIKE 'complete_content:%' AND result = 'failure'`
	if n := h.count(failure, d.id); n != 1 {
		t.Errorf("%d rows of the failure, want 1", n)
	}
	if n := h.count(failure+` AND attempts = 2`, d.id); n != 1 {
		t.Error("the row does not count the two attempts")
	}
}

// The paths of a profile mount have no length limit, and the completed revision holds them.
func TestCompletionHoldsTheLongMountPathsOfAProfile(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, profile := h.incomplete()
	h.folder(profile, "/"+strings.Repeat("d", 1500), "", rbac.PermissionRead)
	h.exec(`UPDATE session_profile_mounts SET subpath = repeat('s', 1500) WHERE session_profile_id = $1`, profile)

	h.complete()
	if n := h.count(`SELECT count(*) FROM deployment_revision_mounts m JOIN deployment_revisions r ON r.id = m.deployment_revision_id
		WHERE r.id = $1 AND r.content_complete AND length(m.mount_destination) = 1501 AND length(m.subpath) = 1500`, d.current); n != 1 {
		t.Errorf("%d mounts with the long paths, want 1", n)
	}
}

// A value the database or a decoder rejects is a reason as well: it is recorded, and the
// deploying timeout applies to the revision.
func TestARejectedValueIsRecordedAndTimesOut(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(h *harness, profile uuid.UUID){
		"an environment value that is no text": func(h *harness, profile uuid.UUID) {
			h.exec(`UPDATE session_profiles SET kernel_environ = '{"A":1}' WHERE id = $1`, profile)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			d, profile := h.incomplete()
			spoil(h, profile)
			h.deploying(d.id)

			h.complete()
			if n := h.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure'
				AND phase = 'complete_content:' || $2::text`, d.id, d.current.String()); n != 1 {
				t.Fatalf("%d rows of the failure, want 1", n)
			}
			h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 day' WHERE id = $1`, d.id)
			h.settle(false, func() bool { return h.depState(d.id) != "deploying" })
		})
	}
}

// The failure of another revision does not end the wait for the target revision.
func TestTheFailureOfAnotherRevisionDoesNotTimeOutTheTarget(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, _ := h.incomplete()
	h.deploying(d.id)
	h.exec(`INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, phase, result)
		VALUES ('deployment', $1, 'state', 'deploying', 'deploying', 'worker', 'complete_content:' || gen_random_uuid()::text, 'failure')`, d.id)
	h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 day' WHERE id = $1`, d.id)
	for range 5 {
		h.round(false)
	}
	if s := h.depState(d.id); s != "deploying" {
		t.Errorf("deployment = %s, want deploying", s)
	}
}

// Each revision of a deployment keeps its own reason.
func TestEachRevisionKeepsItsOwnReason(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, _ := h.incomplete()
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.exec(`UPDATE deployment_revisions SET content_complete = false, resource_opts = '"x"' WHERE id = $1`, next)
	h.exec(`UPDATE deployment_revisions SET environ = '[1]' WHERE id = $1`, d.current)

	h.complete()
	h.complete()
	reason := `SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND attempts = 2
		AND phase = 'complete_content:' || $2::text AND message LIKE '%' || $3::text || '%'`
	if n := h.count(reason, d.id, d.current.String(), "environment"); n != 1 {
		t.Error("the reason of the first revision is not kept")
	}
	if n := h.count(reason, d.id, next.String(), "resource options"); n != 1 {
		t.Error("the reason of the second revision is not kept")
	}
}

// A mount the revision has stays as it is, also when the owner may not read the vfolder, and no
// mount of a profile is added to it.
func TestCompletionKeepsTheMountsOfTheRevision(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, profile := h.incomplete()
	own := h.folder(profile, "", "", 0)
	h.folder(profile, "", "", rbac.PermissionRead)
	h.exec(`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
		VALUES ($1, $2, '/kept', 'rw')`, d.current, own)

	h.complete()
	kept := `SELECT count(*) FROM deployment_revision_mounts WHERE deployment_revision_id = $1`
	if n := h.count(kept, d.current); n != 1 {
		t.Errorf("%d mounts, want only that of the revision", n)
	}
	if n := h.count(kept+` AND vfolder_id = $2 AND mount_destination = '/kept' AND mount_permission = 'rw'`, d.current, own); n != 1 {
		t.Error("the mount of the revision changed")
	}
}

// A revision whose only GPU request is 0 has a slot of its own and takes none of a profile.
func TestCompletionGivesARevisionOfNoGPUNoSlotOfAProfile(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, profile := h.incomplete()
	seed.NewCudaMemSlot(t, h.pool)
	cudaMem := h.scan(`SELECT id FROM resource_slot_types WHERE slot_name = 'cuda.mem'`)
	h.exec(`DELETE FROM deployment_revision_resource_slots WHERE deployment_revision_id = $1`, d.current)
	h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES ($1, $2, 0)`, d.current, cudaMem)
	h.exec(`INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity) VALUES ($1, $2, 5)`, profile, cudaMem)

	h.complete()
	slots := `SELECT count(*) FROM deployment_revision_resource_slots WHERE deployment_revision_id = $1`
	if n, zero := h.count(slots, d.current), h.count(slots+` AND quantity = 0`, d.current); n != 1 || zero != 1 {
		t.Errorf("%d slots, %d of them 0, want the one of the revision", n, zero)
	}
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE id = $1 AND content_complete AND cuda_devices = 0`, d.current); n != 1 {
		t.Error("the revision is not complete with no device")
	}
}

// A deployment whose owner is gone is completed with no profile value, and the history says why.
func TestCompletionRecordsThatNoProfileWasRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, _ := h.incomplete()
	h.exec(`UPDATE deployments SET owner_id = gen_random_uuid() WHERE id = $1`, d.id)

	h.complete()
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE id = $1 AND content_complete AND container_uid IS NULL`, d.current); n != 1 {
		t.Error("the revision is not complete without the values of the profile")
	}
	if n := h.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase LIKE 'complete_content:%' AND result = 'success'
		AND message LIKE '%no session profile is read%'`, d.id); n != 1 {
		t.Error("the history does not say that no profile was read")
	}
}

// The replicas of a revision being completed keep running, while it is the current one and while
// a deployment aims at another incomplete one.
func TestRunningReplicasStayWhileARevisionIsIncomplete(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.exec(`UPDATE deployment_revisions SET content_complete = false WHERE id = $1`, d.current)
	check := func(step string) {
		t.Helper()
		for range 5 {
			h.round(true)
		}
		total := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, d.id)
		running := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running'`, d.id)
		if total != 2 || running != 2 {
			t.Errorf("%s: %d replicas, %d running, want the 2 that ran", step, total, running)
		}
	}
	check("the current revision")
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.exec(`UPDATE deployment_revisions SET content_complete = false WHERE id = $1`, next)
	check("deploying")
	h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 day' WHERE id = $1`, d.id)
	check("deploying past the timeout")
	if s := h.depState(d.id); s != "deploying" {
		t.Errorf("deployment = %s, want deploying", s)
	}
}

// A revision made from a component spec without the completion mark is completed and gets its
// replicas.
func TestARevisionOfAComponentSpecIsCompletedAndServed(t *testing.T) {
	t.Parallel()
	e := newStoreDeploymentEnv(t)
	w := e.worker(t)
	_, plain := e.SpecInputs(t)
	id := e.createGroup(t, e.GroupOf(t, "svc", plain), nil).ID
	// A component stored before the completion mark has no content.
	e.exec(t, `UPDATE deployment_group_components SET spec = spec #- '{Revision,content}' WHERE deployment_group_id = $1`, id.UUID())
	w.pass(t)
	w.check(t, w.components(t, id), "web:created+", "components")
	dep := uuid.MustParse(w.componentText(t, id, "web", "d.id"))
	incomplete := `SELECT count(*) FROM deployment_revisions WHERE deployment_id = $1 AND NOT content_complete`
	if n := e.count(t, incomplete, dep); n != 1 {
		t.Fatalf("%d incomplete revisions of the component, want 1", n)
	}

	h := harnessOn(t, e.Pool, workerdeployment.Collaborators{Sessions: fakeSessions{}})
	replicas := `SELECT count(*) FROM replicas WHERE deployment_id = $1`
	for range 5 {
		h.round(false)
	}
	if n := h.count(replicas, dep); n != 0 {
		t.Fatalf("%d replicas of an incomplete revision, want none", n)
	}
	h.complete()
	if n := e.count(t, incomplete, dep); n != 0 {
		t.Fatal("the revision is not complete")
	}
	h.settle(false, func() bool { return h.count(replicas, dep) > 0 })
}

// The model folder is a mount of a model revision, so a revision with that folder alone takes no
// mount of a profile.
func TestCompletionGivesAModelFolderOnlyRevisionNoMountOfAProfile(t *testing.T) {
	t.Parallel()
	e := newStoreDeploymentEnv(t)
	model := e.ModelComponent(t, "model")
	d, err := e.store.CreateModel(e.admin, model.Create, deploymentstoretest.DefinitionFile()["model"])
	if err != nil {
		t.Fatal(err)
	}
	profile := e.scan(t, `INSERT INTO session_profiles (name, container_uid) VALUES ('model-folder', 5000) RETURNING id`)
	e.exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id, mount_destination) VALUES ($1, $2, '/data/profile')`,
		profile, e.ModelFolder(t).UUID())
	e.exec(t, `UPDATE projects SET session_profile_id = $2 WHERE id = $1`, e.project, profile)
	// The owner may mount every vfolder, so a mount of the profile would be added.
	e.exec(t, `UPDATE users SET role = 'superadmin' WHERE id = (SELECT owner_id FROM deployments WHERE id = $1)`, d.ID.UUID())
	e.exec(t, `UPDATE deployment_revisions SET content_complete = false, container_uid = NULL WHERE deployment_id = $1`, d.ID.UUID())
	mounts := `SELECT count(*) FROM deployment_revision_mounts m JOIN deployment_revisions v ON v.id = m.deployment_revision_id WHERE v.deployment_id = $1`
	if n := e.count(t, mounts, d.ID.UUID()); n != 1 {
		t.Fatalf("%d mounts of the model revision, want the model folder", n)
	}

	harnessOn(t, e.Pool, workerdeployment.Collaborators{Sessions: fakeSessions{}}).complete()
	if n := e.count(t, `SELECT count(*) FROM deployment_revisions WHERE deployment_id = $1 AND content_complete AND container_uid = 5000`, d.ID.UUID()); n != 1 {
		t.Fatal("the revision does not hold the content of the profile")
	}
	if n := e.count(t, mounts, d.ID.UUID()); n != 1 {
		t.Errorf("%d mounts, want only the model folder", n)
	}
}
