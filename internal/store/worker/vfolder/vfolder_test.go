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
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	workervfolder "github.com/lablup/backend.ai/internal/store/worker/vfolder"
)

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// newVFolder makes a vfolder in the state, and its project.
// shape is the state, the desired state and the kind of a new vfolder.
type shape struct {
	state, desired string
	unmanaged      bool
}

func newVFolder(t *testing.T, pool *pgxpool.Pool, sh shape) entity.VFolderID {
	t.Helper()
	state, desired, unmanaged := sh.state, sh.desired, sh.unmanaged
	var domain, project, id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	policy := "pp" + suffix()
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, domain, suffix(), policy).Scan(&project); err != nil {
		t.Fatal(err)
	}
	path, volume := (*string)(nil), (*uuid.UUID)(nil)
	if unmanaged {
		p := "/data"
		path = &p
	} else {
		var v uuid.UUID
		if err := pool.QueryRow(t.Context(), `INSERT INTO storage_volumes (name) VALUES ('v-'||$1::text) RETURNING id`, suffix()).Scan(&v); err != nil {
			t.Fatal(err)
		}
		volume = &v
	}
	err := pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, quota_scope_id, default_mount_permission, unmanaged_path, storage_volume_id, state, desired_state, deleted_at)
		VALUES ('v-'||$1::text, $2, 'project:'||$2::uuid::text, 'rw', $3, $4, $5, NULLIF($6, ''), CASE WHEN $5::varchar IN ('deleted', 'purging') THEN now() END) RETURNING id`,
		suffix(), project, path, volume, state, desired).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.VFolderKind](id)
}

func newStore(t *testing.T, pool *pgxpool.Pool) *workervfolder.Store {
	t.Helper()
	s, err := workervfolder.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func stateOf(t *testing.T, pool *pgxpool.Pool, id entity.VFolderID) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(t.Context(), `SELECT state FROM vfolders WHERE id = $1`, id.UUID()).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAReportOfSuccessMovesACreatingVFolderToReady(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	ids, err := s.FinishCreateCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(ids) != 0 {
		t.Fatalf("before a report: %v, %v", ids, err)
	}
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded}}); err != nil {
		t.Fatal(err)
	}
	if ids, err = s.FinishCreateCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(ids) != 1 || ids[0] != id {
		t.Fatalf("after a report: %v, %v", ids, err)
	}
	moved, err := s.FinishCreate(ctx, ids)
	if err != nil || len(moved) != 1 || stateOf(t, pool, id) != "ready" {
		t.Fatalf("finish = %v, %v, state %s", moved, err, stateOf(t, pool, id))
	}
}

func TestAReportOfFailureMovesACreatingVFolderToFailedWithTheReason(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedFailed, Code: "quota", Message: "no space left"}}); err != nil {
		t.Fatal(err)
	}
	ids, err := s.FailCreateCandidates(ctx, time.Second, time.Minute, 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("candidates = %v, %v", ids, err)
	}
	if moved, err := s.FailCreate(ctx, ids); err != nil || len(moved) != 1 || stateOf(t, pool, id) != "failed" {
		t.Fatalf("fail = %v, %v, state %s", moved, err, stateOf(t, pool, id))
	}
	var code, msg, result string
	err = pool.QueryRow(t.Context(), `SELECT error_code, message, result FROM transition_history WHERE target_id = $1 AND to_state = 'failed'`, id.UUID()).Scan(&code, &msg, &result)
	if err != nil || code != "quota" || msg != "no space left" || result != "failure" {
		t.Errorf("history row = %q %q %q, %v", code, msg, result, err)
	}
}

func TestPurgeDeletesAnUnmanagedVFolderAndRecordsIt(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{"deleted", "purged", true})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	ids, err := s.BeginPurgeCandidates(ctx, lifecycle.StateDeleted, vfolder.Backoff{Base: time.Second, Max: time.Minute}, 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("begin candidates = %v, %v", ids, err)
	}
	if moved, err := s.BeginPurge(ctx, lifecycle.StateDeleted, ids); err != nil || len(moved) != 1 || stateOf(t, pool, id) != "purging" {
		t.Fatalf("begin = %v, %v", moved, err)
	}
	if ids, err = s.PurgeCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(ids) != 1 {
		t.Fatalf("purge candidates = %v, %v", ids, err)
	}
	res, err := s.Purge(ctx, ids)
	if err != nil || len(res.Purged) != 1 {
		t.Fatalf("purge = %+v, %v", res, err)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM vfolders WHERE id = $1`, id.UUID()).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows after the purge = %d, %v", n, err)
	}
}

func TestPurgeWaitsForTheDeleteOfTheFolder(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "purging", desired: "purged"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	res, err := s.Purge(ctx, []entity.VFolderID{id})
	if err != nil || len(res.Purged) != 0 || len(res.Waiting) != 1 {
		t.Fatalf("purge before the delete = %+v, %v", res, err)
	}
	if err := s.Observe(ctx, vfolder.OperationPurgeFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded}}); err != nil {
		t.Fatal(err)
	}
	if res, err = s.Purge(ctx, []entity.VFolderID{id}); err != nil || len(res.Purged) != 1 {
		t.Fatalf("purge after the delete = %+v, %v", res, err)
	}
}

func relativePathOf(t *testing.T, pool *pgxpool.Pool, id entity.VFolderID) *string {
	t.Helper()
	var p *string
	if err := pool.QueryRow(t.Context(), `SELECT relative_path FROM vfolders WHERE id = $1`, id.UUID()).Scan(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestASucceededCreateRecordsTheRelativePath(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedRunning}}); err != nil {
		t.Fatal(err)
	}
	if p := relativePathOf(t, pool, id); p != nil {
		t.Fatalf("path after a running report = %q, want none", *p)
	}
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded, RelativePath: "ab/cd/folder"}}); err != nil {
		t.Fatal(err)
	}
	if p := relativePathOf(t, pool, id); p == nil || *p != "ab/cd/folder" {
		t.Fatalf("path after the success = %v, want ab/cd/folder", p)
	}
	// A later report does not replace the path, and a failed report records none.
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded, RelativePath: "other/path"}}); err != nil {
		t.Fatal(err)
	}
	if p := relativePathOf(t, pool, id); p == nil || *p != "ab/cd/folder" {
		t.Errorf("path after a second report = %v, want ab/cd/folder", p)
	}
	works, err := s.Load(ctx, []entity.VFolderID{id})
	if err != nil || len(works) != 1 || works[0].Folder.RelativePath != "ab/cd/folder" {
		t.Errorf("Load = %+v, %v, want the recorded path", works, err)
	}
}

func TestASucceededCloneRecordsThePathAndLoadsTheSourcePath(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	src := newVFolder(t, pool, shape{state: "ready"})
	id := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	if _, err := pool.Exec(t.Context(), `UPDATE vfolders SET relative_path = 'src/path' WHERE id = $1`, src.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE vfolders SET source_vfolder_id = $1 WHERE id = $2`, src.UUID(), id.UUID()); err != nil {
		t.Fatal(err)
	}
	works, err := s.Load(ctx, []entity.VFolderID{id})
	if err != nil || len(works) != 1 || works[0].Source == nil || !works[0].Clone || works[0].Source.RelativePath != "src/path" || works[0].Folder.RelativePath != "" {
		t.Fatalf("Load = %+v, %v, want the source path and none for the clone", works, err)
	}
	if err := s.Observe(ctx, vfolder.OperationCloneFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded, RelativePath: "clone/path"}}); err != nil {
		t.Fatal(err)
	}
	if p := relativePathOf(t, pool, id); p == nil || *p != "clone/path" {
		t.Errorf("path = %v, want clone/path", p)
	}
}

func TestLoadSaysThePathIsMissingWhenAFolderWasMadeAndNoPathIsRecorded(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	failed := newVFolder(t, pool, shape{state: "creating"})
	made := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{failed: {State: vfolder.ObservedFailed, Code: "quota"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{made: {State: vfolder.ObservedSucceeded, RelativePath: "ab/cd/folder"}}); err != nil {
		t.Fatal(err)
	}
	missing := func(id entity.VFolderID) bool {
		t.Helper()
		works, err := s.Load(ctx, []entity.VFolderID{id})
		if err != nil || len(works) != 1 {
			t.Fatalf("Load = %+v, %v", works, err)
		}
		return works[0].PathMissing
	}
	if missing(failed) {
		t.Error("a vfolder whose create failed has no path to be missing")
	}
	if missing(made) {
		t.Error("a vfolder with its recorded path has none missing")
	}
	if _, err := pool.Exec(t.Context(), `UPDATE vfolders SET relative_path = NULL WHERE id = $1`, made.UUID()); err != nil {
		t.Fatal(err)
	}
	if !missing(made) {
		t.Error("a succeeded create with no recorded path: want the path missing")
	}

	// The Storage Proxy made the folder and reported no path: the create failed with CodePathMissing.
	nopath := newVFolder(t, pool, shape{state: "creating"})
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{nopath: {State: vfolder.ObservedFailed, Code: vfolder.CodePathMissing}}); err != nil {
		t.Fatal(err)
	}
	if !missing(nopath) {
		t.Error("a create that failed with relative_path_missing: want the path missing, the folder exists")
	}
}

func TestThePurgeOperationDoesNotRecordAPath(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	if err := s.Observe(ctx, vfolder.OperationPurgeFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded, RelativePath: "x/y"}}); err != nil {
		t.Fatal(err)
	}
	if p := relativePathOf(t, pool, id); p != nil {
		t.Errorf("path = %q, want none", *p)
	}
}

func TestTheOperationKeysAreTheContractNames(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := newVFolder(t, pool, shape{state: "creating"})
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	if err := s.Observe(ctx, vfolder.OperationCreateFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedRunning}}); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := pool.QueryRow(t.Context(), `SELECT external_id FROM runtime_objects WHERE external_kind = 'storage_operation' AND target_id = $1`, id.UUID()).Scan(&key); err != nil || key != "create_folder:"+id.UUID().String() {
		t.Fatalf("key = %q, %v", key, err)
	}
	ids, err := s.RunningCandidates(ctx, vfolder.StateCreating, 10)
	if err != nil || len(ids) != 1 || ids[0] != id {
		t.Errorf("RunningCandidates = %v, %v, want the vfolder of the running operation", ids, err)
	}
	if ids, err = s.CreateFolderCandidates(ctx, time.Second, time.Minute, 10); err != nil || len(ids) != 0 {
		t.Errorf("CreateFolderCandidates = %v, %v, want none after a report", ids, err)
	}
}

// replicaMounting makes a running replica without a session whose revision uses the vfolder
// by use, and returns its id.
func replicaMounting(t *testing.T, pool *pgxpool.Pool, id entity.VFolderID, use string) uuid.UUID {
	t.Helper()
	replica, revision := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, st := range []struct {
			sql  string
			args []any
		}{
			// The rows name no deployment, revision or replica group.
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
				VALUES ($1, gen_random_uuid(), gen_random_uuid(), $2, 'running', now(), 'active', 'pod')`, []any{replica, revision}},
			{use, []any{revision, id.UUID()}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return replica
}

func TestPurgeWaitsForTheReplicasThatMountTheVFolder(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	for name, use := range map[string]string{
		"a mount": `INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
			VALUES ($1, $2, '/data', 'ro')`,
		"a model folder": `INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, model_vfolder_id)
			VALUES (gen_random_uuid(), 1, $1, $2)`,
	} {
		t.Run(name, func(t *testing.T) {
			id := newVFolder(t, pool, shape{state: "purging", desired: "purged"})
			replica := replicaMounting(t, pool, id, use)
			if ids, err := s.PurgeFolderCandidates(ctx, time.Second, time.Minute, 10); err != nil || slices.Contains(ids, id) {
				t.Fatalf("folder purge candidates with a replica = %v, %v", ids, err)
			}
			if err := s.Observe(ctx, vfolder.OperationPurgeFolder, map[entity.VFolderID]vfolder.Status{id: {State: vfolder.ObservedSucceeded}}); err != nil {
				t.Fatal(err)
			}
			if ids, err := s.PurgeCandidates(ctx, time.Second, time.Minute, 10); err != nil || slices.Contains(ids, id) {
				t.Fatalf("purge candidates with a replica = %v, %v", ids, err)
			}
			if res, err := s.Purge(ctx, []entity.VFolderID{id}); err != nil || len(res.Purged) != 0 || len(res.Waiting) != 1 {
				t.Fatalf("purge with a replica = %+v, %v", res, err)
			}
			if _, err := pool.Exec(t.Context(), `UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE id = $1`, replica); err != nil {
				t.Fatal(err)
			}
			if res, err := s.Purge(ctx, []entity.VFolderID{id}); err != nil || len(res.Purged) != 1 {
				t.Fatalf("purge after the replica ended = %+v, %v", res, err)
			}
		})
	}
}
