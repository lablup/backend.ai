package sessionstore

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type directoryEnv struct {
	*sessionstoretest.World
	s       *Store
	session uuid.UUID
	vfolder uuid.UUID
}

// newDirectoryEnv makes a session of the world that mounts a ready `.local` vfolder of the project.
func newDirectoryEnv(t *testing.T) *directoryEnv {
	t.Helper()
	pool := dbtest.New(t)
	s, err := New(Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(ownedGrants{}, rbacstore.Singletons{}),
		Audit: &recordedAudit{}, Graph: &graph.Writer{}, History: &history.Writer{}, Positions: writepos.New(), Wakeup: noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &directoryEnv{World: sessionstoretest.New(t, pool), s: s}
	rows := e.Session(t, e.Group, "ud")
	e.session = rows.ID
	e.Scan(t, &e.vfolder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('.local', @p1, '/mnt/vf', 'project:x', 'general', false, 'rw', 'ready') RETURNING id`, pgx.NamedArgs{"p1": e.Project})
	e.Exec(t, `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
		VALUES (@p1, @p2, '', '/home/work/.local', 'rw')`, pgx.NamedArgs{"p1": rows.Group, "p2": e.vfolder})
	return e
}

// record runs the user directory part of a session create and returns the history rows it collects.
func (e *directoryEnv) record(t *testing.T) []history.StateChange {
	t.Helper()
	var changes []history.StateChange
	sp := createSpec{s: e.s, c: created{userID: entity.NewID[entity.UserKind](e.User)}, directories: &changes}
	err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return sp.recordUserDirectories(t.Context(), tx, entity.NewID[entity.SessionKind](e.session))
	})
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func (e *directoryEnv) state(t *testing.T) string {
	t.Helper()
	var s string
	if err := e.Pool.QueryRow(t.Context(), `SELECT state FROM vfolder_user_directories WHERE vfolder_id = $1 AND user_id = $2`, e.vfolder, e.User).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// fail marks the row failed with the code, with the runtime object of its operation observed
// failed and a live attempt.
func (e *directoryEnv) fail(t *testing.T, code string) (attemptDead func() bool) {
	t.Helper()
	var id uuid.UUID
	e.Scan(t, &id, `UPDATE vfolder_user_directories SET state = 'failed', failure_code = @p3 WHERE vfolder_id = @p1 AND user_id = @p2 RETURNING id`,
		pgx.NamedArgs{"p1": e.vfolder, "p2": e.User, "p3": code})
	var object uuid.UUID
	e.Scan(t, &object, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('storage_operation', 'create_user_directory:x:y', 'user_directory', @p1, 'failed', now(), '{"code": "x"}') RETURNING id`, pgx.NamedArgs{"p1": id})
	e.Exec(t, `INSERT INTO storage_proxy_attempts (runtime_object_id, attempt, expires_at) VALUES (@p1, 1, now())`, pgx.NamedArgs{"p1": object})
	return func() bool {
		var dead bool
		var observed *string
		if err := e.Pool.QueryRow(t.Context(), `SELECT a.dead, o.observed_state FROM storage_proxy_attempts a JOIN runtime_objects o ON o.id = a.runtime_object_id WHERE o.id = $1`, object).Scan(&dead, &observed); err != nil {
			t.Fatal(err)
		}
		if dead && observed != nil {
			t.Errorf("the observation of a reset operation is %q, want none", *observed)
		}
		return dead
	}
}

// A session create records the user directory of its owner as creating, once for the vfolder.
func TestCreateRecordsTheUserDirectoryOfTheLocalVFolderOnce(t *testing.T) {
	e := newDirectoryEnv(t)
	changes := e.record(t)
	if len(changes) != 1 || changes[0].To != "creating" || changes[0].From != "" || changes[0].Phase != "" {
		t.Fatalf("history = %+v, want one change to creating", changes)
	}
	if got := e.state(t); got != "creating" {
		t.Fatalf("state = %s, want creating", got)
	}
	if changes = e.record(t); len(changes) != 0 {
		t.Errorf("a second create: history = %+v, want none", changes)
	}
}

// A vfolder that is not ready, is not named `.local`, or belongs to a personal project gets no row.
func TestCreateRecordsNoUserDirectoryForAnotherVFolder(t *testing.T) {
	for name, sql := range map[string]string{
		"not ready":  `UPDATE vfolders SET state = 'creating' WHERE id = @p1`,
		"renamed":    `UPDATE vfolders SET name = 'data' WHERE id = @p1`,
		"a personal": `UPDATE projects SET type = 'personal' WHERE id = (SELECT project_id FROM vfolders WHERE id = @p1)`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newDirectoryEnv(t)
			e.Exec(t, sql, pgx.NamedArgs{"p1": e.vfolder})
			if changes := e.record(t); len(changes) != 0 {
				t.Fatalf("history = %+v, want none", changes)
			}
			var n int
			if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM vfolder_user_directories`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("rows = %d, %v, want none", n, err)
			}
		})
	}
}

// A failed row goes back to creating (`reset`): its observation is cleared and the attempt of
// its operation is dead, so the worker requests the next attempt.
func TestCreateResetsAFailedUserDirectory(t *testing.T) {
	e := newDirectoryEnv(t)
	e.record(t)
	dead := e.fail(t, "quota")
	changes := e.record(t)
	if len(changes) != 1 || changes[0].From != "failed" || changes[0].To != "creating" || changes[0].Phase != "reset" {
		t.Fatalf("history = %+v, want one reset from failed to creating", changes)
	}
	if got := e.state(t); got != "creating" {
		t.Errorf("state = %s, want creating", got)
	}
	if !dead() {
		t.Error("the attempt of the earlier operation is alive, want dead")
	}
}

// A failure by another owner is not reset: the uid of the user differs from the directory's,
// and a request again fails the same way.
func TestCreateDoesNotResetAnOwnerMismatch(t *testing.T) {
	e := newDirectoryEnv(t)
	e.record(t)
	dead := e.fail(t, storageproxy.CodeOwnerMismatch)
	if changes := e.record(t); len(changes) != 0 {
		t.Fatalf("history = %+v, want none", changes)
	}
	if got := e.state(t); got != "failed" || dead() {
		t.Errorf("state = %s, want failed with the attempt alive", got)
	}
}
