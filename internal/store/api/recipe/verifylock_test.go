package recipestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// hold begins a transaction that takes its locks with sql, and keeps them until it ends.
func (e *env) hold(ctx context.Context, t *testing.T, sql string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(ctx)) })
	_, err = tx.Exec(ctx, sql, args...)
	require.NoError(t, err)
	return tx
}

// verifying starts a verification by the superadmin and waits until it waits for a lock. The
// returned function waits for its end.
func (e *env) verifying(ctx context.Context, t *testing.T, in recipe.DeviceMarkInput) func() error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := e.store.VerifyDevice(e.admin, in)
		done <- err
	}()
	e.waiting(ctx, t)
	return func() error {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			t.Fatal("the verification did not end")
			return nil
		}
	}
}

func (e *env) verifiedRows(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM recipe_device_supports WHERE status = 'verified'`).Scan(&n))
	return n
}

func TestVerifyAndTheSoftDeleteOfItsRecipeTakeTurns(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	made, err := e.store.Create(e.member, e.input(t, "raced"))
	require.NoError(t, err)
	in := mark(made, 0, &e.h100)

	// The verification holds the recipe while it waits for the device model.
	blocker := e.hold(ctx, t, `SELECT id FROM device_models WHERE id = $1 FOR UPDATE`, e.h100)
	result := e.verifying(ctx, t, in)
	_, err = e.pool.Exec(ctx, `SELECT id FROM recipes WHERE id = $1 FOR NO KEY UPDATE NOWAIT`, made.ID)
	require.Error(t, err, "a soft delete would not wait for the verification")
	require.NoError(t, blocker.Commit(ctx))
	require.NoError(t, result())
	_, err = e.store.UnverifyDevice(e.admin, in)
	require.NoError(t, err)

	// The soft delete is not yet committed when the verification reads the recipe.
	deletion := e.hold(ctx, t, `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, made.ID)
	result = e.verifying(ctx, t, in)
	require.NoError(t, deletion.Commit(ctx))
	require.ErrorIs(t, result(), errcode.Conflict)
	require.Zero(t, e.verifiedRows(t))
}

// A purge of a user locks the user and then writes its recipes. A verification by that user
// waits for it before it holds the recipe.
func TestVerifyHoldsItsUserBeforeTheRecipe(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	made, err := e.store.Create(e.member, e.input(t, "purged"))
	require.NoError(t, err)
	acting, ok := requestctx.ActingUser(e.admin)
	require.True(t, ok)

	purge := e.hold(ctx, t, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, acting.ID)
	result := e.verifying(ctx, t, mark(made, 0, &e.h100))
	_, err = purge.Exec(ctx, `SELECT id FROM recipes WHERE id = $1 FOR NO KEY UPDATE NOWAIT`, made.ID)
	require.NoError(t, err, "the verification holds the recipe")
	require.NoError(t, purge.Commit(ctx))
	require.NoError(t, result())
}

// A merge of device models holds both and rewrites the supports, not the recipe. A
// verification reads the supports the merge left.
func TestVerifyReadsWhatAMergeOfDeviceModelsLeft(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	target := devicemodelentity.DeviceModelID{}
	require.NoError(t, e.pool.QueryRow(ctx,
		`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', 'L40', 80) RETURNING id`).Scan(&target))
	in := e.input(t, "merged")
	in.Configurations[1] = recipe.Configuration{Name: "any", Order: 2,
		Condition: recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "50"}}}
	made, err := e.store.Create(e.member, in)
	require.NoError(t, err)

	// The named configuration moves from H100 to L40, as a merge moves it.
	merge := e.hold(ctx, t, `SELECT id FROM device_models WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`,
		[]any{e.h100.UUID(), target.UUID()})
	_, err = merge.Exec(ctx, `UPDATE recipe_device_supports SET device_model_id = $2 WHERE device_model_id = $1`, e.h100, target)
	require.NoError(t, err)
	result := e.verifying(ctx, t, mark(made, 1, &target))
	require.NoError(t, merge.Commit(ctx))
	require.ErrorIs(t, result(), errcode.InvalidInput)
	require.Zero(t, e.verifiedRows(t))
}
