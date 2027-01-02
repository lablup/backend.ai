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

// deploymentMount adds a live deployment whose group has the current revision with the uid 3001
// and the target revision with targetUID (0: no target), and a newer revision with the uid 3999
// no group runs.
func deploymentMount(t *testing.T, pool *pgxpool.Pool, m mounted, targetUID int) {
	t.Helper()
	var target *uuid.UUID
	if targetUID != 0 {
		id := uuid.Must(uuid.NewV7())
		target = &id
	}
	args := pgx.NamedArgs{"dep": uuid.Must(uuid.NewV7()), "group": uuid.Must(uuid.NewV7()), "current": uuid.Must(uuid.NewV7()),
		"target": target, "target_uid": targetUID, "idle": uuid.Must(uuid.NewV7()), "user": m.user, "folder": m.folder.UUID()}
	revision := func(id, number, uid string) []string {
		return []string{
			`INSERT INTO deployment_revisions (id, deployment_id, revision_number, cluster_mode, cluster_size, content_complete, container_uid, supplementary_gids, use_sudo, interpolation_delimiters)
				SELECT ` + id + `, @dep, ` + number + `, 'single-node', 1, true, ` + uid + `, '{}', false, '[]' WHERE ` + id + ` IS NOT NULL`,
			`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
				SELECT ` + id + `, @folder, '/data', 'rw' WHERE ` + id + ` IS NOT NULL`,
		}
	}
	statements := []string{
		`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings, primary_replica_group_id)
			VALUES (@dep, 'd', @user, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'ready', 'ready', now(), now(), 1, 'rolling', '{}', @group)`,
		`INSERT INTO replica_groups (id, deployment_id, current_revision_id, target_revision_id, session_group_id, state, state_changed_at)
			VALUES (@group, @dep, @current, @target::uuid, gen_random_uuid(), 'ready', now())`,
	}
	statements = append(statements, revision("@current::uuid", "1", "3001")...)
	statements = append(statements, revision("@target::uuid", "2", "@target_uid::int")...)
	statements = append(statements, revision("@idle::uuid", "3", "3999")...)
	mounting(t, pool, args, statements...)
}

// kernelOf is the state of a session and the uid of its kernel.
type kernelOf struct {
	state string
	uid   int
}

// sessionMount adds a session of the user in the state whose kernel with the uid mounts the
// vfolder.
func sessionMount(t *testing.T, pool *pgxpool.Pool, m mounted, k kernelOf) {
	t.Helper()
	args := pgx.NamedArgs{"session": uuid.Must(uuid.NewV7()), "group": uuid.Must(uuid.NewV7()), "user": m.user,
		"folder": m.folder.UUID(), "state": k.state, "uid": k.uid}
	mounting(t, pool, args,
		`INSERT INTO sessions (id, name, user_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at)
			VALUES (@session, 's', @user, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), @state, 'terminated', now())`,
		`INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, uid, state, state_changed_at)
			VALUES (@session, @group, 1, 0, 'main1', @uid, 'terminated', now())`,
		`INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
			VALUES (@group, @folder, '', '/data', 'rw')`)
}

// The uid of a user directory is that of what mounts it now, and of a revision a group runs.
func TestTheUIDOfAUserDirectoryFollowsWhatMountsIt(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	cases := map[string]struct {
		target         int
		deployment     bool
		running, ended int
		want           uint32
	}{
		"a deployment alone":                {deployment: true, want: 3001},
		"its target revision":               {deployment: true, target: 3002, want: 3002},
		"an unfinished session comes first": {deployment: true, running: 4001, ended: 5001, want: 4001},
		"a deployment before an ended one":  {deployment: true, ended: 5001, want: 3001},
		"an ended session alone":            {ended: 5001, want: 5001},
		"nothing":                           {want: 2001},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			folder, user := newVFolder(t, pool, shape{state: "ready"}), newUser(t, pool, 2001)
			if c.deployment {
				deploymentMount(t, pool, mounted{folder, user}, c.target)
			}
			if c.running != 0 {
				sessionMount(t, pool, mounted{folder, user}, kernelOf{state: "running", uid: c.running})
			}
			if c.ended != 0 {
				sessionMount(t, pool, mounted{folder, user}, kernelOf{state: "terminated", uid: c.ended})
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
