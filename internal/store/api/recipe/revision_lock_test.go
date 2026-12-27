package recipestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// A device model or a verifier that is merged or purged while a revision is added is left as
// the merge or the purge leaves it: the add waits and keeps the rows that remain.
func TestARevisionAddedDuringAMergeOrAPurge(t *testing.T) {
	// verifiedRecipe is a recipe with one configuration of the condition, verified on source.
	type verifiedRecipe struct {
		e              *env
		id             recipe.Recipe
		source, target devicemodelentity.DeviceModelID
		verifier       entity.UserID
	}
	setup := func(t *testing.T, condition func(v verifiedRecipe) recipe.DeviceCondition) (verifiedRecipe, recipe.CreateInput) {
		t.Helper()
		e := newEnv(t)
		model := func(name string) devicemodelentity.DeviceModelID {
			return entity.NewID[devicemodelentity.Kind](e.scan(t,
				`INSERT INTO device_models (vendor, display_name, memory) VALUES ('NVIDIA', $1, 80) RETURNING id`, name))
		}
		v := verifiedRecipe{e: e, source: model("source"), target: model("target")}
		v.verifier = seed.NewUser(t, e.pool, seed.User{Domain: e.domain})
		in := recipe.CreateInput{
			Name: "vllm", Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &e.project,
			Common:         settings(t, `{"resources":[{"slotName":"cuda.device","quantity":"1"}]}`),
			Configurations: []recipe.Configuration{{Name: "gpu", Order: 1, Condition: condition(v)}},
		}
		made, err := e.store.Create(e.admin, in)
		require.NoError(t, err)
		_, err = e.pool.Exec(t.Context(), `INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id, status, verified_by, verified_at)
			VALUES ($1, $2, $3, 'verified', $4, now())
			ON CONFLICT (configuration_id, device_model_id) WHERE configuration_id IS NOT NULL
			DO UPDATE SET status = 'verified', verified_by = excluded.verified_by, verified_at = excluded.verified_at`,
			made.Revision.ID, made.Revision.Configurations[0].ID, v.source, v.verifier)
		require.NoError(t, err)
		v.id = made
		return v, in
	}
	// during adds a revision of in while the transaction of hold is open, and runs then in that
	// transaction once the add waits for it.
	during := func(t *testing.T, v verifiedRecipe, in recipe.CreateInput, hold, then func(tx pgx.Tx)) recipe.SavedRevision {
		t.Helper()
		input := revision(t, in)
		tx, err := v.e.pool.Begin(t.Context())
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
		hold(tx)
		type result struct {
			v   recipe.SavedRevision
			err error
		}
		done := make(chan result, 1)
		go func() {
			out, err := v.e.store.AddRevision(v.e.admin, v.id.ID, input)
			done <- result{v: out, err: err}
		}()
		require.Eventually(t, func() bool {
			var n int
			err := v.e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
			return err == nil && n == 1
		}, 10*time.Second, 20*time.Millisecond)
		then(tx)
		require.NoError(t, tx.Commit(t.Context()))
		r := <-done
		require.NoError(t, r.err)
		return r.v
	}
	exec := func(t *testing.T, tx pgx.Tx, sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	// merge does what a merge of device models does to the supports, under its locks.
	merge := func(t *testing.T, v verifiedRecipe) func(tx pgx.Tx) {
		return func(tx pgx.Tx) {
			exec(t, tx, `SELECT id FROM device_models WHERE id IN ($1, $2) ORDER BY id FOR UPDATE`, v.source, v.target)
			exec(t, tx, `UPDATE recipe_device_supports SET device_model_id = $2 WHERE device_model_id = $1`, v.source, v.target)
			exec(t, tx, `DELETE FROM device_models WHERE id = $1`, v.source)
		}
	}
	keeps := func(t *testing.T, v recipe.SavedRevision, model devicemodelentity.DeviceModelID, verifier *entity.UserID) {
		t.Helper()
		require.Len(t, v.Supports, 1)
		require.Equal(t, recipe.StatusVerified, v.Supports[0].Status)
		require.Equal(t, model, *v.Supports[0].DeviceModelID)
		require.Equal(t, verifier, v.Supports[0].VerifiedBy)
		require.NotNil(t, v.Supports[0].VerifiedAt)
	}
	generic := func(verifiedRecipe) recipe.DeviceCondition {
		return recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "1073741824"}}
	}
	nothing := func(pgx.Tx) {}

	t.Run("a merge of the device model of a generic configuration", func(t *testing.T) {
		v, in := setup(t, generic)
		next := during(t, v, in, merge(t, v), nothing)
		keeps(t, next, v.target, &v.verifier)
	})
	t.Run("a merge of a named device model into the one the input names", func(t *testing.T) {
		v, in := setup(t, func(v verifiedRecipe) recipe.DeviceCondition { return named(v.source) })
		in.Configurations[0].Condition = named(v.target)
		next := during(t, v, in, merge(t, v), nothing)
		keeps(t, next, v.target, &v.verifier)
	})
	t.Run("a purge of the device model", func(t *testing.T) {
		v, in := setup(t, generic)
		next := during(t, v, in, func(tx pgx.Tx) {
			exec(t, tx, `DELETE FROM device_models WHERE id = $1`, v.source)
		}, nothing)
		require.Empty(t, next.Supports)
	})
	// A purge of a user locks the user first and writes its recipes after.
	purgeUser := func(t *testing.T, v verifiedRecipe, in recipe.CreateInput) recipe.SavedRevision {
		return during(t, v, in, func(tx pgx.Tx) {
			exec(t, tx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, v.verifier)
		}, func(tx pgx.Tx) {
			exec(t, tx, `DELETE FROM users WHERE id = $1`, v.verifier)
		})
	}
	t.Run("a purge of the verifier", func(t *testing.T) {
		v, in := setup(t, generic)
		keeps(t, purgeUser(t, v, in), v.source, nil)
	})
	t.Run("a purge of the verifier who made the recipe", func(t *testing.T) {
		v, in := setup(t, generic)
		_, err := v.e.pool.Exec(t.Context(), `UPDATE recipes SET creator_id = $2 WHERE id = $1`, v.id.ID, v.verifier)
		require.NoError(t, err)
		keeps(t, purgeUser(t, v, in), v.source, nil)
		require.Zero(t, v.e.statements.deadlocks.Load())
	})
}
