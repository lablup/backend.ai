package sessiontemplatestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// scoped is an input in a project of the domain of the user, and the row of table that the
// tests soft delete.
func (e *env) scoped(t *testing.T, table string) (sessiontemplate.CreateInput, uuid.UUID) {
	t.Helper()
	e.addSlot(t, "cpu")
	var domain uuid.UUID
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT domain_id FROM users WHERE id = $1`, e.userID.UUID()).Scan(&domain))
	project := seed.NewProject(t, e.pool, seed.Project{Domain: entity.NewID[entity.DomainKind](domain)})
	in := input("raced")
	in.ProjectID = &project
	if table == "users" {
		return in, e.userID.UUID()
	}
	return in, project.UUID()
}

// hold runs the statement in a transaction that the caller ends.
func (e *env) hold(ctx context.Context, t *testing.T, statement string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(ctx)) })
	_, err = tx.Exec(ctx, statement, args...)
	require.NoError(t, err)
	return tx
}

// start runs the request and returns after a statement of the database waits for a lock.
func (e *env) start(ctx context.Context, t *testing.T, request func() error) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- request() }()
	e.waiting(ctx, t, 1)
	return done
}

// rolledBack starts the request while the soft delete is not committed and rolls the soft
// delete back after the request waits for it.
func (e *env) rolledBack(ctx context.Context, t *testing.T, softDelete func() pgx.Tx, request func() error) <-chan error {
	t.Helper()
	tx := softDelete()
	defer func() { require.NoError(t, tx.Rollback(ctx)) }()
	return e.start(ctx, t, request)
}

// waiting waits until n statements of the database wait for a lock.
func (e *env) waiting(ctx context.Context, t *testing.T, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var got int
		err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got)
		return err == nil && got == n
	}, 10*time.Second, 20*time.Millisecond)
}

func result(ctx context.Context, t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		t.Fatal("the request did not end")
		return nil
	}
}

// A soft delete of the project or the user and a create take turns: the create reads the state
// the soft delete left, and the soft delete waits for a create that read the row as ready.
func TestCreateAndTheSoftDeleteOfItsScopeTakeTurns(t *testing.T) {
	for _, table := range []string{"projects", "users"} {
		t.Run(table, func(t *testing.T) {
			e := newEnv(t)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			in, id := e.scoped(t, table)
			softDelete := `UPDATE ` + table + ` SET state = 'deleted', deleted_at = now() WHERE id = $1`
			deleteScope := func() pgx.Tx { return e.hold(ctx, t, softDelete, id) }
			create := func() error {
				_, err := e.store.Create(e.admin, in)
				return err
			}

			// The create holds the row while it waits for a slot type.
			blocker := e.hold(ctx, t, `SELECT id FROM resource_slot_types WHERE slot_name = 'cpu' FOR UPDATE`)
			done := e.start(ctx, t, create)
			_, err := e.pool.Exec(ctx, `SELECT id FROM `+table+` WHERE id = $1 FOR NO KEY UPDATE NOWAIT`, id)
			require.Error(t, err, "a soft delete would not wait for the create")
			require.NoError(t, blocker.Commit(ctx))
			require.NoError(t, result(ctx, t, done))

			// The soft delete is rolled back after the create began to wait for it.
			in.Name = "kept"
			require.NoError(t, result(ctx, t, e.rolledBack(ctx, t, deleteScope, create)))

			// The soft delete commits after the create began to wait for it.
			deletion := deleteScope()
			in.Name = "late"
			done = e.start(ctx, t, create)
			require.NoError(t, deletion.Commit(ctx))
			require.ErrorIs(t, result(ctx, t, done), errcode.Conflict)
		})
	}
}

// The same for a restore.
func TestRestoreAndTheSoftDeleteOfItsScopeTakeTurns(t *testing.T) {
	for _, table := range []string{"projects", "users"} {
		t.Run(table, func(t *testing.T) {
			e := newEnv(t)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			in, id := e.scoped(t, table)
			made, err := e.store.Create(e.admin, in)
			require.NoError(t, err)
			softDeleteTemplate := func() {
				_, err := e.store.SoftDelete(e.admin, made.ID)
				require.NoError(t, err)
			}
			softDelete := `UPDATE ` + table + ` SET state = 'deleted', deleted_at = now() WHERE id = $1`
			deleteScope := func() pgx.Tx { return e.hold(ctx, t, softDelete, id) }
			restore := func() error {
				_, err := e.store.Restore(e.admin, made.ID)
				return err
			}
			softDeleteTemplate()

			// The soft delete is rolled back after the restore began to wait for it.
			require.NoError(t, result(ctx, t, e.rolledBack(ctx, t, deleteScope, restore)))
			softDeleteTemplate()

			// The soft delete commits after the restore began to wait for it.
			deletion := deleteScope()
			done := e.start(ctx, t, restore)
			require.NoError(t, deletion.Commit(ctx))
			require.ErrorIs(t, result(ctx, t, done), errcode.Conflict)
			_, err = e.pool.Exec(ctx, `UPDATE `+table+` SET state = 'ready', deleted_at = NULL WHERE id = $1`, id)
			require.NoError(t, err)

			// The restore holds the row while it waits for the template.
			blocker := e.hold(ctx, t, `SELECT id FROM session_templates WHERE id = $1 FOR UPDATE`, made.ID.UUID())
			done = e.start(ctx, t, restore)
			deleted := make(chan error, 1)
			go func() {
				_, err := e.pool.Exec(ctx, softDelete, id)
				deleted <- err
			}()
			e.waiting(ctx, t, 2)
			require.NoError(t, blocker.Commit(ctx))
			require.NoError(t, result(ctx, t, done))
			require.NoError(t, result(ctx, t, deleted))
		})
	}
}
