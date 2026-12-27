package recipestore_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// A restore needs a ready project, and a recipe of a scope is changed by the bits of its own.
func TestARestoreNeedsAReadyProject(t *testing.T) {
	e := newEnv(t)
	in := e.input(t, "shared")
	in.ScopeType, in.ProjectID = recipe.ScopeProject, &e.project
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	_, refused := e.store.SoftDelete(e.member, made.ID)
	require.ErrorIs(t, refused, errcode.Forbidden)
	_, err = e.store.SoftDelete(e.admin, made.ID)
	require.NoError(t, err)

	_, err = e.pool.Exec(t.Context(), `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, e.project.UUID())
	require.NoError(t, err)
	_, err = e.store.Restore(e.admin, made.ID)
	require.ErrorIs(t, err, errcode.Conflict)
	_, err = e.pool.Exec(t.Context(), `UPDATE projects SET state = 'ready', deleted_at = NULL WHERE id = $1`, e.project.UUID())
	require.NoError(t, err)
	restored, err := e.store.Restore(e.admin, made.ID)
	require.NoError(t, err)
	require.Nil(t, restored.DeletedAt)
}

// holder makes a user of the domain with the bits of a recipe in the scope.
func (e *env) holder(t *testing.T, scope entity.RuntimeID, perms ...rbac.Permission) context.Context {
	t.Helper()
	id := seed.NewUser(t, e.pool, seed.User{Domain: e.domain})
	grants := make([]seed.Grant, len(perms))
	for i, p := range perms {
		grants[i] = seed.Grant{On: recipe.Type(), Perm: p}
	}
	seed.NewRole(t, e.pool, seed.Role{Scope: scope, Users: []entity.UserID{id}, Grants: grants})
	return actor(id, rbac.User)
}

// revisionRows are the rows under a revision and the graph node of its recipe.
func (e *env) revisionRows(t *testing.T, made recipe.Recipe) []int {
	t.Helper()
	out := make([]int, 5)
	require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM recipe_revisions WHERE id = $1),
		(SELECT count(*) FROM recipe_configurations WHERE revision_id = $1),
		(SELECT count(*) FROM recipe_device_supports WHERE revision_id = $1),
		(SELECT count(*) FROM recipe_references WHERE revision_id = $1),
		(SELECT count(*) FROM virtual_entities WHERE entity_id = $2)`, made.Revision.ID.UUID(), made.ID.UUID()).
		Scan(&out[0], &out[1], &out[2], &out[3], &out[4]))
	return out
}

func TestTheLifecycleIsDecidedByTheBitsOfTheRecipe(t *testing.T) {
	e := newEnv(t)
	create := func(in recipe.CreateInput) recipe.Recipe {
		made, err := e.store.Create(e.admin, in)
		require.NoError(t, err)
		return made
	}
	shared := e.input(t, "shared")
	shared.ScopeType, shared.ProjectID = recipe.ScopeProject, &e.project
	project := create(shared)
	public := e.input(t, "public")
	public.ScopeType, public.Inputs = recipe.ScopePublic, nil
	published := create(public)
	personal := e.input(t, "personal")
	personal.UserID = &e.user
	mine := create(personal)

	// The restore is a bit of the soft delete, not of the update.
	softDeleter := e.holder(t, e.project.Runtime(), rbac.PermissionSoftDelete)
	updater := e.holder(t, e.project.Runtime(), rbac.PermissionUpdate)
	_, err := e.store.SoftDelete(e.admin, project.ID)
	require.NoError(t, err)
	_, err = e.store.Restore(updater, project.ID)
	require.ErrorIs(t, err, errcode.Forbidden)
	_, err = e.store.Restore(softDeleter, project.ID)
	require.NoError(t, err)

	rename := recipe.UpdateInput{Name: ptr("renamed")}
	_, err = e.store.Update(e.member, published.ID, rename)
	require.ErrorIs(t, err, errcode.Forbidden)
	_, err = e.store.SoftDelete(e.member, published.ID)
	require.ErrorIs(t, err, errcode.Forbidden)

	// A recipe the caller cannot read is refused as one that does not exist.
	missing := entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7()))
	updated, err := e.store.PartialBulkUpdate(e.outsider, []recipe.UpdateItem{{ID: mine.ID, Input: rename}, {ID: missing, Input: rename}})
	require.NoError(t, err)
	require.Empty(t, updated.Successes)
	require.Len(t, updated.Failed, 2)
	require.ErrorIs(t, updated.Failed[0].Err, errcode.Forbidden)
	require.EqualError(t, updated.Failed[1].Err, updated.Failed[0].Err.Error())

	// The owner of a user recipe.
	seed.NewRole(t, e.pool, seed.Role{Scope: e.user.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionUpdate}, {On: recipe.Type(), Perm: rbac.PermissionSoftDelete},
		{On: recipe.Type(), Perm: rbac.PermissionHardDelete},
	}})
	_, err = e.store.Update(e.member, mine.ID, rename)
	require.NoError(t, err)
	_, err = e.store.SoftDelete(e.member, mine.ID)
	require.NoError(t, err)

	_, err = e.pool.Exec(t.Context(), `UPDATE users SET state = 'deleted', deleted_at = now() WHERE id = $1`, e.user.UUID())
	require.NoError(t, err)
	_, err = e.store.Restore(e.admin, mine.ID)
	require.ErrorIs(t, err, errcode.Conflict)

	for _, n := range e.revisionRows(t, mine) {
		require.Positive(t, n)
	}
	_, err = e.store.Purge(e.admin, mine.ID)
	require.NoError(t, err)
	require.Equal(t, []int{0, 0, 0, 0, 0}, e.revisionRows(t, mine))

	// A restore and a rename to one name: one of the two is a conflict.
	_, err = e.store.SoftDelete(e.admin, project.ID)
	require.NoError(t, err)
	other := e.input(t, "other")
	other.ScopeType, other.ProjectID = recipe.ScopeProject, &e.project
	second := create(other)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { _, errs[0] = e.store.Restore(e.admin, project.ID) })
	wg.Go(func() { _, errs[1] = e.store.Update(e.admin, second.ID, recipe.UpdateInput{Name: &project.Name}) })
	wg.Wait()
	require.ErrorIs(t, errors.Join(errs...), errcode.Conflict)
	require.True(t, errs[0] == nil || errs[1] == nil, "%v", errs)

	// Two bulk requests that name the recipes in the opposite order both end.
	for _, ids := range [][]recipeentity.RecipeID{{second.ID, published.ID}, {published.ID, second.ID}} {
		wg.Go(func() {
			res, err := e.store.PartialBulkSoftDelete(e.admin, ids)
			assert.NoError(t, err)
			assert.Empty(t, res.Failed)
		})
	}
	wg.Wait()
}

// A soft delete of the scope and a restore take turns: the restore reads the state the soft
// delete committed, and the soft delete waits for a restore that read the scope as ready.
func TestRestoreAndTheSoftDeleteOfItsScopeTakeTurns(t *testing.T) {
	for table, scope := range map[string]recipe.ScopeType{"projects": recipe.ScopeProject, "users": recipe.ScopeUser} {
		t.Run(table, func(t *testing.T) {
			e := newEnv(t)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			in := e.input(t, "raced")
			in.ScopeType = scope
			id := e.user.UUID()
			if scope == recipe.ScopeProject {
				in.ProjectID, id = &e.project, e.project.UUID()
			} else {
				in.UserID = &e.user
			}
			made, err := e.store.Create(e.admin, in)
			require.NoError(t, err)
			_, err = e.store.SoftDelete(e.admin, made.ID)
			require.NoError(t, err)

			done := make(chan error, 1)
			restore := func() {
				go func() {
					_, err := e.store.Restore(e.admin, made.ID)
					done <- err
				}()
				e.waiting(ctx, t)
			}
			result := func() error {
				select {
				case err := <-done:
					return err
				case <-ctx.Done():
					t.Fatal("the restore did not end")
					return nil
				}
			}

			// The soft delete is not yet committed when the restore reads the scope.
			deletion := e.hold(ctx, t, `UPDATE `+table+` SET state = 'deleted', deleted_at = now() WHERE id = $1`, id)
			restore()
			require.NoError(t, deletion.Commit(ctx))
			require.ErrorIs(t, result(), errcode.Conflict)
			_, err = e.pool.Exec(ctx, `UPDATE `+table+` SET state = 'ready', deleted_at = NULL WHERE id = $1`, id)
			require.NoError(t, err)

			// The restore holds the scope while it waits for the recipe.
			blocker := e.hold(ctx, t, `SELECT id FROM recipes WHERE id = $1 FOR UPDATE`, made.ID)
			restore()
			deleted := make(chan error, 1)
			go func() {
				_, err := e.pool.Exec(ctx, `UPDATE `+table+` SET state = 'deleted', deleted_at = now() WHERE id = $1`, id)
				deleted <- err
			}()
			require.Eventually(t, func() bool {
				var n int
				err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
				return err == nil && n == 2
			}, 10*time.Second, 20*time.Millisecond, "the soft delete does not wait for the restore")
			require.NoError(t, blocker.Commit(ctx))
			require.NoError(t, result())
			require.NoError(t, <-deleted)
		})
	}
}
