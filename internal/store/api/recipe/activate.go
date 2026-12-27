package recipestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ActivateRevision makes a saved revision of the recipe the current one and returns the
// recipe. It checks no setting again. The gate is the UPDATE of the recipe. A deleted recipe
// is a conflict, a revision of another recipe is not found, and the current revision changes
// nothing.
func (s *Store) ActivateRevision(ctx context.Context, id recipeentity.RecipeID, revision recipeentity.RevisionID) (recipe.Recipe, error) {
	return pipeline.Write(ctx, s.std.Pipeline, activateWrite{s: s, id: id, revision: revision})
}

type activateWrite struct {
	s        *Store
	id       recipeentity.RecipeID
	revision recipeentity.RevisionID
}

func (w activateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: recipe.ActivateRevisionOperation(), ID: w.id.Runtime()}
}

// AuditDetail names the revision.
func (w activateWrite) AuditDetail() string { return "recipe revision " + w.revision.String() }

func (w activateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (recipe.Recipe, error) {
	locked, err := w.s.lockForRevision(ctx, tx, w.id)
	if err != nil {
		return recipe.Recipe{}, err
	}
	_, found, err := db.Optional(w.s.q.RevisionOfRecipe(ctx, tx, sqlgen.RevisionOfRecipeParams{ID: w.revision, RecipeID: w.id}))
	if err != nil {
		return recipe.Recipe{}, db.TranslateError(err, recipe.Type(), errcode.Update)
	}
	if !found {
		return recipe.Recipe{}, errcode.NewEntity(recipe.Type(), errcode.Update, errcode.NotFound).
			WithMsg("the revision is not one of the recipe")
	}
	if locked.CurrentRevisionID == nil || *locked.CurrentRevisionID != w.revision {
		if err := w.s.q.SetCurrentRevision(ctx, tx, sqlgen.SetCurrentRevisionParams{ID: w.id, RevisionID: &w.revision}); err != nil {
			return recipe.Recipe{}, translate(errcode.Update, err)
		}
	}
	return w.s.rows.Read(ctx, tx, w.id, errcode.Update)
}
