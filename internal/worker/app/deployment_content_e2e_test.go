package app_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	workerrevisioncontent "github.com/lablup/backend.ai/internal/store/worker/revisioncontent"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	revisioncontentjob "github.com/lablup/backend.ai/internal/worker/revisioncontent"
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
	h := newHarnessWith(t, workersession.NewReplicaSessions())
	d, profile := h.incomplete()
	kept := h.folder(profile, "", "", rbac.PermissionRead)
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
	omitted := `SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase = 'complete_content' AND result = 'success'
		AND message LIKE '%' || $2::text || '%' AND message LIKE '%' || $3::text || '%'`
	if n := h.count(omitted, d.id, unreadable.String(), readOnly.String()); n != 1 {
		t.Error("the history does not name the vfolders left out")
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
	h := newHarness(t)
	d, profile := h.incomplete()
	h.folder(profile, "/data", "", rbac.PermissionRead)
	h.folder(profile, "/data", "", rbac.PermissionRead)

	h.complete()
	h.complete()
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE id = $1 AND NOT content_complete`, d.current); n != 1 {
		t.Error("the revision is complete")
	}
	failure := `SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase = 'complete_content' AND result = 'failure'`
	if n := h.count(failure, d.id); n != 1 {
		t.Errorf("%d rows of the failure, want 1", n)
	}
	if n := h.count(failure+` AND attempts = 2`, d.id); n != 1 {
		t.Error("the row does not count the two attempts")
	}
}
