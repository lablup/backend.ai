package userstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A transaction holds the lock a create of a model-store project holds: a user create in the
// domain waits for it and then joins the project.
func TestCreateWaitsForACreateOfAModelStoreAndJoinsIt(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	ctx := t.Context()
	// seed makes a general project; the open transaction below makes it the model store.
	store := seed.NewProject(t, e.pool, seed.Project{Domain: d})
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `SELECT FROM domains WHERE id = $1 FOR NO KEY UPDATE`, d.UUID())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE projects SET type = 'model-store' WHERE id = $1`, store.UUID())
	require.NoError(t, err)

	type result struct {
		u   user.User
		err error
	}
	name := "u" + suffix()
	created := make(chan result, 1)
	go func() {
		u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name})
		created <- result{u, err}
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))

	got := <-created
	require.NoError(t, got.err)
	require.NoError(t, dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		members, err := graph.New().DirectMembers(ctx, tx, store.Runtime(), []entity.RuntimeID{got.u.ID.Runtime()})
		require.Len(t, members, 1)
		return err
	}))
}
