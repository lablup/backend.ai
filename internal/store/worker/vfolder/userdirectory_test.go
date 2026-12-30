package workervfolder_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// newUser makes a user with the container uid; the foreign keys of its row are not checked.
func newUser(t *testing.T, pool *pgxpool.Pool, uid int) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, container_uid)
			VALUES ($1::uuid, 'u-' || $1::uuid::text, $1::uuid::text || '@example.com', gen_random_uuid(), 'user', 'p', false, gen_random_uuid(), gen_random_uuid(), NULLIF($2, 0))`, id, uid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// newDirectory adds a creating user directory row of the user in the vfolder.
func newDirectory(t *testing.T, pool *pgxpool.Pool, id entity.VFolderID, user uuid.UUID) entity.UserDirectoryID {
	t.Helper()
	var dir uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO vfolder_user_directories (vfolder_id, user_id, state) VALUES ($1, $2, 'creating') RETURNING id`, id.UUID(), user).Scan(&dir); err != nil {
		t.Fatal(err)
	}
	return entity.NewFieldID[entity.UserDirectoryKind](dir)
}

func directoryStateOf(t *testing.T, pool *pgxpool.Pool, id entity.UserDirectoryID) (state, code string) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT state, COALESCE(failure_code, '') FROM vfolder_user_directories WHERE id = $1`, id.UUID()).Scan(&state, &code); err != nil {
		t.Fatal(err)
	}
	return state, code
}

func TestLoadUserDirectoriesReadsTheFolderAndTheUIDOfTheUser(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "ready"})
	if _, err := pool.Exec(t.Context(), `UPDATE vfolders SET relative_path = 'ab/cd/folder' WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	withUID, noUID := newUser(t, pool, 2001), newUser(t, pool, 0)
	a, b := newDirectory(t, pool, id, withUID), newDirectory(t, pool, id, noUID)

	got, err := s.LoadUserDirectories(t.Context(), []entity.UserDirectoryID{a, b})
	if err != nil || len(got) != 2 {
		t.Fatalf("load = %+v, %v, want two", got, err)
	}
	for _, w := range got {
		want := uint32(2001)
		if w.ID == b {
			want = session.DefaultKernelUID
		}
		if w.UID != want || w.Folder.RelativePath != "ab/cd/folder" || w.Folder.VFolderID != id || w.Folder.VolumeName == "" {
			t.Errorf("work = %+v, want the uid %d and the folder of the vfolder", w, want)
		}
	}
}

// A creating row with no report is a candidate of create; after a succeeded report it is a candidate
// of finish and moves to ready, and the report of a failure moves it to failed with its code.
func TestTheReportOfAUserDirectoryMovesItAndTheFailureKeepsItsCode(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	id := newVFolder(t, pool, shape{state: "ready"})
	ok, bad := newDirectory(t, pool, id, newUser(t, pool, 1000)), newDirectory(t, pool, id, newUser(t, pool, 1001))

	create, err := s.CreateUserDirectoryCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(create) != 2 {
		t.Fatalf("create candidates = %v, %v, want both", create, err)
	}
	works, err := s.LoadUserDirectories(ctx, create)
	if err != nil {
		t.Fatal(err)
	}
	var reports []vfolder.UserDirectoryReport
	for _, w := range works {
		st := vfolder.Status{State: vfolder.ObservedSucceeded}
		if w.ID == bad {
			st = vfolder.Status{State: vfolder.ObservedFailed, Code: "owner_mismatch", Message: "another uid"}
		}
		reports = append(reports, vfolder.UserDirectoryReport{Work: w, Status: st})
	}
	if err := s.ObserveUserDirectories(ctx, reports); err != nil {
		t.Fatal(err)
	}
	if again, err := s.CreateUserDirectoryCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(again) != 0 {
		t.Fatalf("create candidates after the reports = %v, %v, want none", again, err)
	}

	finish, err := s.FinishUserDirectoryCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(finish) != 1 || finish[0] != ok {
		t.Fatalf("finish candidates = %v, %v, want the succeeded one", finish, err)
	}
	if moved, err := s.FinishUserDirectories(ctx, finish); err != nil || len(moved) != 1 {
		t.Fatalf("finish = %v, %v", moved, err)
	}
	fail, err := s.FailUserDirectoryCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(fail) != 1 || fail[0] != bad {
		t.Fatalf("fail candidates = %v, %v, want the failed one", fail, err)
	}
	if moved, err := s.FailUserDirectories(ctx, fail); err != nil || len(moved) != 1 {
		t.Fatalf("fail = %v, %v", moved, err)
	}
	if st, _ := directoryStateOf(t, pool, ok); st != "ready" {
		t.Errorf("the succeeded row is %s, want ready", st)
	}
	if st, code := directoryStateOf(t, pool, bad); st != "failed" || code != "owner_mismatch" {
		t.Errorf("the failed row is %s with %q, want failed with owner_mismatch", st, code)
	}
	var msg string
	err = pool.QueryRow(t.Context(), `SELECT message FROM transition_history WHERE target_id = $1 AND to_state = 'failed' AND target_type = 'user_directory'`, bad.UUID()).Scan(&msg)
	if err != nil || msg != "another uid" {
		t.Errorf("history message = %q, %v, want the message of the report", msg, err)
	}
}

// The queries of the purge leave a vfolder alone while a user directory of it is creating:
// PurgeFolderCandidates (the delete of the folder), PurgeCandidates and Blocked (the purge itself,
// through Purge). Purge also deletes the runtime objects of the user directories.
func TestThePurgeWaitsForAUserDirectoryThatIsCreating(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	managed := newVFolder(t, pool, shape{state: "purging", desired: "purged"})
	unmanaged := newVFolder(t, pool, shape{"purging", "purged", true})
	user := newUser(t, pool, 1000)
	dirOfManaged, dir := newDirectory(t, pool, managed, user), newDirectory(t, pool, unmanaged, user)

	folders, err := s.PurgeFolderCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(folders) != 0 {
		t.Fatalf("delete candidates while creating = %v, %v, want none", folders, err)
	}
	if ids, err := s.PurgeCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(ids) != 0 {
		t.Fatalf("purge candidates while creating = %v, %v, want none", ids, err)
	}
	if res, err := s.Purge(ctx, []entity.VFolderID{unmanaged}); err != nil || len(res.Purged) != 0 || len(res.Waiting) != 1 {
		t.Fatalf("purge while creating = %+v, %v, want it to wait (Blocked)", res, err)
	}

	for _, d := range []entity.UserDirectoryID{dirOfManaged, dir} {
		if _, err := pool.Exec(t.Context(), `UPDATE vfolder_user_directories SET state = 'ready' WHERE id = $1`, d.UUID()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id) VALUES ('storage_operation', 'x', 'user_directory', $1)`, dir.UUID()); err != nil {
		t.Fatal(err)
	}
	if folders, err = s.PurgeFolderCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(folders) != 1 || folders[0] != managed {
		t.Fatalf("delete candidates after the directory is ready = %v, %v, want the managed vfolder", folders, err)
	}
	if ids, err := s.PurgeCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(ids) != 1 || ids[0] != unmanaged {
		t.Fatalf("purge candidates after the directory is ready = %v, %v, want the unmanaged vfolder", ids, err)
	}
	if res, err := s.Purge(ctx, []entity.VFolderID{unmanaged}); err != nil || len(res.Purged) != 1 {
		t.Fatalf("purge = %+v, %v", res, err)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_objects WHERE target_id = $1`, dir.UUID()).Scan(&n); err != nil || n != 0 {
		t.Errorf("runtime objects of the user directory = %d, %v, want none", n, err)
	}
}

// A creating user directory of a vfolder that failed or is being purged, with no registered
// operation, has no request to wait for: it fails with vfolder_failed. A deleted vfolder can be
// restored, so its row waits; a registered operation is not failed by the vfolder (the create
// Action requests it until it reports); a creating vfolder waits for the folder.
func TestAUserDirectoryOfAVFolderThatCannotTakeItFailsWithNoRequest(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	user := newUser(t, pool, 1000)
	failed := newDirectory(t, pool, newVFolder(t, pool, shape{state: "failed"}), user)
	purging := newDirectory(t, pool, newVFolder(t, pool, shape{state: "purging", desired: "purged"}), user)
	deleted := newDirectory(t, pool, newVFolder(t, pool, shape{state: "deleted"}), user)
	creating := newDirectory(t, pool, newVFolder(t, pool, shape{state: "creating"}), user)
	registeredFolder := newVFolder(t, pool, shape{state: "failed"})
	registered := newDirectory(t, pool, registeredFolder, user)
	if _, err := pool.Exec(t.Context(), `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id) VALUES ('storage_operation', $1, 'user_directory', $2)`,
		"create_user_directory:"+registeredFolder.String()+":"+user.String(), registered.UUID()); err != nil {
		t.Fatal(err)
	}

	// Only the registered operation is requested while its vfolder is not ready.
	create, err := s.CreateUserDirectoryCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(create) != 1 || create[0] != registered {
		t.Fatalf("create candidates = %v, %v, want the registered operation only", create, err)
	}
	ids, err := s.FailUserDirectoryCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(ids) != 2 || !slices.Contains(ids, failed) || !slices.Contains(ids, purging) {
		t.Fatalf("fail candidates = %v, %v, want the directories of the failed and the purging vfolder", ids, err)
	}
	all := []entity.UserDirectoryID{failed, purging, deleted, creating, registered}
	moved, err := s.FailUserDirectories(ctx, all)
	if err != nil || len(moved) != 2 || !slices.Contains(moved, failed) || !slices.Contains(moved, purging) {
		t.Fatalf("fail = %v, %v, want the two directories with no registered operation", moved, err)
	}
	for _, d := range []entity.UserDirectoryID{failed, purging} {
		if st, code := directoryStateOf(t, pool, d); st != "failed" || code != vfolder.CodeVFolderFailed {
			t.Errorf("the row is %s with %q, want failed with %s", st, code, vfolder.CodeVFolderFailed)
		}
	}
	for _, d := range []entity.UserDirectoryID{deleted, creating, registered} {
		if st, _ := directoryStateOf(t, pool, d); st != "creating" {
			t.Errorf("the row of %s is %s, want creating", d, st)
		}
	}
	// A second fail of the same rows moves nothing: the update applies to a creating row only.
	if again, err := s.FailUserDirectories(ctx, all); err != nil || len(again) != 0 {
		t.Errorf("fail again = %v, %v, want none", again, err)
	}
}

// The registration and the fail of a user directory serialize on the row. Whichever comes first
// decides: a row the fail moved is not registered (and so not requested), and a registered
// operation is not failed by the vfolder.
func TestTheRegistrationAndTheFailOfAUserDirectoryExcludeEachOther(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	user := newUser(t, pool, 1000)
	failFirst := newDirectory(t, pool, newVFolder(t, pool, shape{state: "failed"}), user)
	registerFirst := newDirectory(t, pool, newVFolder(t, pool, shape{state: "failed"}), user)
	works, err := s.LoadUserDirectories(ctx, []entity.UserDirectoryID{failFirst, registerFirst})
	if err != nil || len(works) != 2 {
		t.Fatalf("load = %+v, %v, want two", works, err)
	}
	byID := map[entity.UserDirectoryID]vfolder.UserDirectoryWork{works[0].ID: works[0], works[1].ID: works[1]}

	if moved, err := s.FailUserDirectories(ctx, []entity.UserDirectoryID{failFirst}); err != nil || len(moved) != 1 {
		t.Fatalf("fail = %v, %v, want the row moved", moved, err)
	}
	registered, err := s.RegisterUserDirectories(ctx, []vfolder.UserDirectoryWork{byID[failFirst], byID[registerFirst]})
	if err != nil || len(registered) != 1 || registered[0].ID != registerFirst {
		t.Fatalf("register = %+v, %v, want the row that is still creating only", registered, err)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_objects WHERE target_id = $1`, failFirst.UUID()).Scan(&n); err != nil || n != 0 {
		t.Errorf("runtime objects of the failed row = %d, %v, want none", n, err)
	}
	if moved, err := s.FailUserDirectories(ctx, []entity.UserDirectoryID{registerFirst}); err != nil || len(moved) != 0 {
		t.Fatalf("fail after the registration = %v, %v, want none", moved, err)
	}
	if st, _ := directoryStateOf(t, pool, registerFirst); st != "creating" {
		t.Errorf("the registered row is %s, want creating", st)
	}
}

// addMountingKernel makes a session of the user in state, created age ago, whose current kernel
// has the uid and mounts the vfolder; the foreign keys of its rows are not checked.
func addMountingKernel(t *testing.T, pool *pgxpool.Pool, m mountingKernel) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `WITH s AS (INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, created_at, updated_at, terminated_at)
				VALUES (gen_random_uuid(), gen_random_uuid()::text, 'interactive', 0, 1, gen_random_uuid(), gen_random_uuid(), @user, @state::text, 'strict', '{}', 'running', now(), now() - make_interval(secs => @age), now(), CASE WHEN @state::text = 'terminated' THEN now() END) RETURNING id),
			g AS (INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture) SELECT gen_random_uuid(), id, 'main', 1, 'img', 'x86_64' FROM s RETURNING id, session_id),
			k AS (INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, uid, state, state_changed_at, updated_at)
				SELECT gen_random_uuid(), session_id, id, 1, 0, 'main1', @uid, 'pending', now(), now() FROM g)
			INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
				SELECT id, @vfolder, '', '/home/work/.local', 'rw' FROM g`,
			pgx.NamedArgs{"user": m.user, "state": m.state, "age": m.age.Seconds(), "uid": m.uid, "vfolder": m.vfolder.UUID()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

type mountingKernel struct {
	vfolder entity.VFolderID
	user    uuid.UUID
	state   string
	age     time.Duration
	uid     *int32
}

// The directory has the uid of the kernels that mount it, not the container uid of the user: of
// the newest unfinished session, and the default of the kernel entrypoint without one.
func TestLoadUserDirectoriesReadsTheUIDOfTheMountingKernel(t *testing.T) {
	for name, tc := range map[string]struct {
		uid  *int32
		want uint32
	}{
		"set by a profile": {uid: new(int32(3001)), want: 3001},
		"none":             {want: session.DefaultKernelUID},
		"root":             {uid: new(int32(0)), want: session.DefaultKernelUID},
	} {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)
			id := newVFolder(t, pool, shape{state: "ready"})
			user := newUser(t, pool, 2001)
			dir := newDirectory(t, pool, id, user)
			other := new(int32(4001))
			addMountingKernel(t, pool, mountingKernel{vfolder: id, user: user, state: "pending", age: time.Hour, uid: other})
			addMountingKernel(t, pool, mountingKernel{vfolder: id, user: user, state: "creating", age: time.Minute, uid: tc.uid})
			addMountingKernel(t, pool, mountingKernel{vfolder: id, user: user, state: "terminated", uid: other})
			addMountingKernel(t, pool, mountingKernel{vfolder: id, user: newUser(t, pool, 2002), state: "pending", uid: other})

			got, err := newStore(t, pool).LoadUserDirectories(t.Context(), []entity.UserDirectoryID{dir})
			if err != nil || len(got) != 1 || got[0].UID != tc.want {
				t.Fatalf("load = %+v, %v, want the uid %d", got, err, tc.want)
			}
		})
	}
}
