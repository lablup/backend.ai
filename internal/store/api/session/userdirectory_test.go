package sessionstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// lockWait is how long a test waits for a blocked transaction, and lockPoll the pause between checks.
const (
	lockWait = 10 * time.Second
	lockPoll = 10 * time.Millisecond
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
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(ownedGrants{}, rbacstore.Singletons{}), Audit: &recordedAudit{}, Positions: writepos.New()},
		Graph:    &graph.Writer{},
		History:  &history.Writer{},
		Wakeup:   noWake{},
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

// record runs the user directory part of a session create in its own transaction and returns the
// history rows it collects.
func (e *directoryEnv) record(t *testing.T) []history.StateChange {
	t.Helper()
	var changes []history.StateChange
	err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		var err error
		changes, err = e.recordIn(t, tx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

// recordIn runs the user directory part of a session create in tx.
func (e *directoryEnv) recordIn(t *testing.T, tx pgx.Tx) ([]history.StateChange, error) {
	t.Helper()
	var changes []history.StateChange
	sp := createSpec{s: e.s, c: created{userID: entity.NewID[entity.UserKind](e.User)}, directories: &changes}
	err := sp.recordUserDirectories(t.Context(), tx, entity.NewID[entity.SessionKind](e.session))
	return changes, err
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
// failed, and returns a function that reads the observed state of the object.
func (e *directoryEnv) fail(t *testing.T, code string) (observed func() *string) {
	t.Helper()
	var id uuid.UUID
	e.Scan(t, &id, `UPDATE vfolder_user_directories SET state = 'failed', failure_code = @p3 WHERE vfolder_id = @p1 AND user_id = @p2 RETURNING id`,
		pgx.NamedArgs{"p1": e.vfolder, "p2": e.User, "p3": code})
	external := "create_user_directory:" + e.vfolder.String() + ":" + e.User.String()
	e.Exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('storage_operation', @p1, 'user_directory', @p2, 'failed', now(), '{"code": "quota"}')`, pgx.NamedArgs{"p1": external, "p2": id})
	return func() *string {
		var state *string
		if err := e.Pool.QueryRow(t.Context(), `SELECT observed_state FROM runtime_objects WHERE external_kind = 'storage_operation' AND external_id = $1`, external).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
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

// A vfolder that is not named `.local`, or belongs to a personal project gets no row.
func TestCreateRecordsNoUserDirectoryForAnotherVFolder(t *testing.T) {
	for name, sql := range map[string]string{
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

// A failed row goes back to creating (`reset`) and the observation of its operation is cleared.
// The API does not write the attempt state: the Storage Proxy client marked the attempt dead when
// it read the final failed state.
func TestCreateResetsAFailedUserDirectory(t *testing.T) {
	e := newDirectoryEnv(t)
	e.record(t)
	observed := e.fail(t, "quota")
	changes := e.record(t)
	if len(changes) != 1 || changes[0].From != "failed" || changes[0].To != "creating" || changes[0].Phase != "reset" {
		t.Fatalf("history = %+v, want one reset from failed to creating", changes)
	}
	if got := e.state(t); got != "creating" {
		t.Errorf("state = %s, want creating", got)
	}
	if got := observed(); got != nil {
		t.Errorf("observation of the earlier operation = %q, want none", *got)
	}
}

// A failure by another owner is not reset: the uid of the user differs from the directory's,
// and a request again fails the same way.
func TestCreateDoesNotResetAnOwnerMismatch(t *testing.T) {
	e := newDirectoryEnv(t)
	e.record(t)
	observed := e.fail(t, storageproxy.CodeOwnerMismatch)
	if changes := e.record(t); len(changes) != 0 {
		t.Fatalf("history = %+v, want none", changes)
	}
	if got := e.state(t); got != "failed" || observed() == nil {
		t.Errorf("state = %s, want failed with its observation kept", got)
	}
}

// A row is recorded whatever the state of the vfolder: the worker waits for a ready vfolder.
func TestCreateRecordsTheUserDirectoryOfAVFolderThatIsStillCreating(t *testing.T) {
	e := newDirectoryEnv(t)
	e.Exec(t, `UPDATE vfolders SET state = 'creating' WHERE id = @p1`, pgx.NamedArgs{"p1": e.vfolder})
	if changes := e.record(t); len(changes) != 1 || changes[0].To != "creating" {
		t.Fatalf("history = %+v, want one change to creating", changes)
	}
}

// A failure that no new request changes is not reset.
func TestCreateDoesNotResetAFailureOfTheVFolder(t *testing.T) {
	e := newDirectoryEnv(t)
	e.record(t)
	e.fail(t, vfolder.CodeVFolderFailed)
	if changes := e.record(t); len(changes) != 0 {
		t.Fatalf("history = %+v, want none", changes)
	}
	if got := e.state(t); got != "failed" {
		t.Errorf("state = %s, want failed", got)
	}
}

// Two creates of one user that overlap reset the failed row once: the second waits for the lock of
// the row the first holds, sees it creating after the first commits and leaves it.
func TestTwoConcurrentCreatesResetAFailedUserDirectoryOnce(t *testing.T) {
	e := newDirectoryEnv(t)
	e.record(t)
	e.fail(t, "quota")

	first, err := e.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(t.Context()) }()
	resetByFirst, err := e.recordIn(t, first)
	if err != nil {
		t.Fatal(err)
	}

	var (
		resetBySecond []history.StateChange
		secondErr     error
		done          = make(chan struct{})
	)
	go func() {
		defer close(done)
		secondErr = pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
			var err error
			resetBySecond, err = e.recordIn(t, tx)
			return err
		})
	}()
	waitErr := e.waitForLock(t)
	commitErr := endTx(t.Context(), first, waitErr == nil)
	<-done
	if waitErr != nil {
		t.Fatal(waitErr)
	}
	if commitErr != nil {
		t.Fatal(commitErr)
	}
	if secondErr != nil {
		t.Fatal(secondErr)
	}
	if len(resetByFirst) != 1 || len(resetBySecond) != 0 {
		t.Fatalf("reset history rows = %d and %d, want 1 and 0", len(resetByFirst), len(resetBySecond))
	}
	if got := e.state(t); got != "creating" {
		t.Errorf("state = %s, want creating", got)
	}
}

// endTx commits tx, or rolls it back when commit is false, so the transaction waiting behind it
// goes on.
func endTx(ctx context.Context, tx pgx.Tx, commit bool) error {
	defer func() { _ = tx.Rollback(ctx) }()
	if commit {
		return tx.Commit(ctx)
	}
	return nil
}

// waitForLock returns nil once a backend of the database waits for a lock: the second create is
// blocked behind the first. It returns an error when none does in time, so the caller can release
// the lock and wait for the goroutine before the test ends.
func (e *directoryEnv) waitForLock(t *testing.T) error {
	t.Helper()
	deadline := time.Now().Add(lockWait)
	for time.Now().Before(deadline) {
		var n int
		err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		if err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		time.Sleep(lockPoll)
	}
	return errors.New("the second create did not wait for the lock of the row")
}
