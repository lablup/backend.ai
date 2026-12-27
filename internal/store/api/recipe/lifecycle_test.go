package recipestore_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/errcode"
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
