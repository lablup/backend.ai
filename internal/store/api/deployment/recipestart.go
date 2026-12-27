package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// lockStartRecipe holds the recipe a revision starts from and checks it again: it may have been
// deleted or purged after the input was settled from it. A revision added to the recipe
// meanwhile changes nothing, as the write keeps the one it was settled from. A nil st is a
// request with no recipe.
func (s *Store) lockStartRecipe(ctx context.Context, tx pgx.Tx, op errcode.Operation, st *recipeentity.Start) error {
	if st == nil {
		return nil
	}
	t := recipeentity.Kind{}.Type()
	deleted, err := s.q.LockStartRecipe(ctx, tx, sqlgen.LockStartRecipeParams{
		ID: st.RecipeID, RevisionID: *st.Source.RevisionID, ConfigurationID: *st.Source.ConfigurationID,
	})
	if err != nil {
		return db.TranslateError(err, t, op)
	}
	if deleted.Valid {
		return errcode.NewEntity(t, op, errcode.Conflict).WithMsg("the recipe is deleted")
	}
	return nil
}
