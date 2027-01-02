package workervfolder_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// mounting adds the rows that mount the vfolder for the user; the foreign keys are not checked.
func mounting(t *testing.T, pool *pgxpool.Pool, args pgx.NamedArgs, statements ...string) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		for _, q := range statements {
			if _, err := tx.Exec(t.Context(), q, args); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// mounted is the vfolder and the user that mounts it.
type mounted struct {
	folder entity.VFolderID
	user   uuid.UUID
}

// revisions are the container uids of the revisions of a deployment; 0 is none. The target one
// is older than the current one, as in a rollback.
type revisions struct {
	// target is the target revision of the primary group.
	target int
	// incomplete makes the content of that revision incomplete.
	incomplete bool
	// group is the current revision of a target replica group.
	group int
}

// deploymentMount adds a live deployment whose primary group has the current revision with the
// uid 3001, the revisions of r, and a newer revision with the uid 3999 no group runs.
func deploymentMount(t *testing.T, pool *pgxpool.Pool, m mounted, r revisions) {
	t.Helper()
	id := func(uid int) *uuid.UUID {
		if uid == 0 {
			return nil
		}
		v := uuid.Must(uuid.NewV7())
		return &v
	}
	args := pgx.NamedArgs{"dep": uuid.Must(uuid.NewV7()), "group": uuid.Must(uuid.NewV7()), "current": uuid.Must(uuid.NewV7()),
		"target": id(r.target), "target_uid": r.target, "complete": !r.incomplete, "other": id(r.group), "other_uid": r.group,
		"other_group": id(r.group), "idle": uuid.Must(uuid.NewV7()), "user": m.user, "folder": m.folder.UUID()}
	revision := func(id, number, uid, complete, age string) []string {
		return []string{
			`INSERT INTO deployment_revisions (id, deployment_id, revision_number, cluster_mode, cluster_size, content_complete, container_uid, supplementary_gids, use_sudo, interpolation_delimiters, created_at)
				SELECT ` + id + `, @dep, ` + number + `, 'single-node', 1, ` + complete + `, ` + uid + `, '{}', false, '[]', now() + interval '` + age + `' WHERE ` + id + ` IS NOT NULL`,
			`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
				SELECT ` + id + `, @folder, '/data', 'rw' WHERE ` + id + ` IS NOT NULL`,
		}
	}
	statements := []string{
		`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings, primary_replica_group_id, target_replica_group_id)
			VALUES (@dep, 'd', @user, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'ready', 'ready', now(), now(), 1, 'rolling', '{}', @group, @other_group::uuid)`,
		`INSERT INTO replica_groups (id, deployment_id, current_revision_id, target_revision_id, session_group_id, state, state_changed_at)
			VALUES (@group, @dep, @current, @target::uuid, gen_random_uuid(), 'ready', now())`,
		`INSERT INTO replica_groups (id, deployment_id, current_revision_id, session_group_id, state, state_changed_at)
			SELECT @other_group::uuid, @dep, @other::uuid, gen_random_uuid(), 'ready', now() WHERE @other_group::uuid IS NOT NULL`,
	}
	statements = append(statements, revision("@current::uuid", "1", "3001", "true", "0 hours")...)
	statements = append(statements, revision("@target::uuid", "2", "@target_uid::int", "@complete::boolean", "-1 hour")...)
	statements = append(statements, revision("@idle::uuid", "3", "3999", "true", "1 hour")...)
	statements = append(statements, revision("@other::uuid", "4", "@other_uid::int", "true", "-2 hours")...)
	mounting(t, pool, args, statements...)
}

// The uid of a user directory is that of what mounts it now, and of a revision a group runs.
func TestTheUIDOfAUserDirectoryFollowsWhatMountsIt(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	cases := map[string]struct {
		revisions      revisions
		deployment     bool
		running, ended int32
		want           uint32
	}{
		"a deployment alone":                {deployment: true, want: 3001},
		"its older target revision":         {deployment: true, revisions: revisions{target: 3002}, want: 3002},
		"an incomplete target revision":     {deployment: true, revisions: revisions{target: 3002, incomplete: true}, want: 3001},
		"the target group of a rollback":    {deployment: true, revisions: revisions{group: 3003}, want: 3003},
		"an unfinished session comes first": {deployment: true, running: 4001, ended: 5001, want: 4001},
		"a deployment before an ended one":  {deployment: true, ended: 5001, want: 3001},
		"an ended session alone":            {ended: 5001, want: 5001},
		"nothing":                           {want: 2001},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			folder, user := newVFolder(t, pool, shape{state: "ready"}), newUser(t, pool, 2001)
			if c.deployment {
				deploymentMount(t, pool, mounted{folder, user}, c.revisions)
			}
			if c.running != 0 {
				addMountingKernel(t, pool, mountingKernel{vfolder: folder, user: user, state: "running", uid: &c.running})
			}
			if c.ended != 0 {
				addMountingKernel(t, pool, mountingKernel{vfolder: folder, user: user, state: "terminated", uid: &c.ended})
			}
			dir := newDirectory(t, pool, folder, user)
			got, err := s.LoadUserDirectories(t.Context(), []entity.UserDirectoryID{dir})
			if err != nil || len(got) != 1 {
				t.Fatalf("load = %+v, %v, want one", got, err)
			}
			if got[0].UID != c.want {
				t.Errorf("uid = %d, want %d", got[0].UID, c.want)
			}
		})
	}
}
