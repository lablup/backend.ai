package recipestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// An added revision, and the soft delete, restore or purge of its recipe asked at the same
// time, take turns on the row of the recipe in the order they ask for it, with no deadlock.
func TestARevisionAndTheLifecycleOfItsRecipeTakeTurns(t *testing.T) {
	type call func(e *env, id recipeentity.RecipeID, in recipe.RevisionInput) error
	add := call(func(e *env, id recipeentity.RecipeID, in recipe.RevisionInput) error {
		_, err := e.store.AddRevision(e.admin, id, in)
		return err
	})
	remove := call(func(e *env, id recipeentity.RecipeID, _ recipe.RevisionInput) error {
		_, err := e.store.SoftDelete(e.admin, id)
		return err
	})
	restore := call(func(e *env, id recipeentity.RecipeID, _ recipe.RevisionInput) error {
		_, err := e.store.Restore(e.admin, id)
		return err
	})
	purge := call(func(e *env, id recipeentity.RecipeID, _ recipe.RevisionInput) error {
		_, err := e.store.Purge(e.admin, id)
		return err
	})
	for name, tc := range map[string]struct {
		deleted bool
		// verified makes the add take the locks of the verifier. It is set where the add is the
		// second to ask: an add that takes the locks again lets a waiting write go first.
		verified      bool
		first, second call
		// errs are the kinds of the two results; an empty kind is a success.
		errs [2]errcode.Kind
		// revisions are the revisions left.
		revisions int
	}{
		"add then soft delete": {first: add, second: remove, revisions: 2},
		"soft delete then add": {verified: true, first: remove, second: add, errs: [2]errcode.Kind{"", errcode.Conflict}, revisions: 1},
		"restore then add":     {deleted: true, verified: true, first: restore, second: add, revisions: 2},
		"add then restore":     {deleted: true, first: add, second: restore, errs: [2]errcode.Kind{errcode.Conflict, ""}, revisions: 1},
		"add then purge":       {deleted: true, first: add, second: purge, errs: [2]errcode.Kind{errcode.Conflict, ""}},
		"purge then add":       {deleted: true, verified: true, first: purge, second: add, errs: [2]errcode.Kind{"", errcode.NotFound}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			made, err := e.store.Create(e.admin, e.input(t, "vllm"))
			require.NoError(t, err)
			if tc.verified {
				// The verifier is the user of the recipe, whom a restore locks too.
				e.verify(t, made.Revision.ID)
			}
			in := revision(t, e.input(t, "vllm"))
			if tc.deleted {
				require.NoError(t, remove(e, made.ID, in))
			}
			// The calls queue behind this lock in the order they are made.
			blocker := e.hold(ctx, t, `SELECT id FROM recipes WHERE id = $1 FOR UPDATE`, made.ID)
			var results [2]chan error
			for i, f := range []call{tc.first, tc.second} {
				results[i] = make(chan error, 1)
				go func() { results[i] <- f(e, made.ID, in) }()
				require.Eventually(t, func() bool {
					var n int
					err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
						WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
					return err == nil && n == i+1
				}, 10*time.Second, 20*time.Millisecond)
			}
			require.NoError(t, blocker.Commit(context.WithoutCancel(ctx)))
			for i, ch := range results {
				err := <-ch
				if tc.errs[i] == "" {
					require.NoError(t, err)
					continue
				}
				require.ErrorIs(t, err, tc.errs[i])
			}
			var n int
			require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM recipe_revisions WHERE recipe_id = $1`, made.ID).Scan(&n))
			require.Equal(t, tc.revisions, n)
			require.Zero(t, e.statements.deadlocks.Load())
		})
	}
}

// Adding a revision and making one current change the time the recipe search orders by.
func TestTheCurrentRevisionMovesTheRecipeInTheOrderOfUpdates(t *testing.T) {
	e := newEnv(t)
	older, err := e.store.Create(e.member, e.input(t, "older"))
	require.NoError(t, err)
	newer, err := e.store.Create(e.member, e.input(t, "newer"))
	require.NoError(t, err)
	first := func() recipeentity.RecipeID {
		res, err := e.store.MySearch(e.member, recipe.SearchInput{
			Order: []query.Order[recipe.OrderField]{{Field: recipe.OrderUpdatedAt, Direction: query.Desc}},
		})
		require.NoError(t, err)
		require.Len(t, res.Items, 2)
		return res.Items[0].ID
	}
	require.Equal(t, newer.ID, first())
	_, err = e.store.AddRevision(e.admin, older.ID, revision(t, e.input(t, "older")))
	require.NoError(t, err)
	require.Equal(t, older.ID, first())
	_, err = e.store.AddRevision(e.admin, newer.ID, revision(t, e.input(t, "newer")))
	require.NoError(t, err)
	require.Equal(t, newer.ID, first())
	_, err = e.store.ActivateRevision(e.admin, older.ID, older.Revision.ID)
	require.NoError(t, err)
	require.Equal(t, older.ID, first())
}
