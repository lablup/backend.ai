package recipestore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Start settles what a create from a recipe makes: the revision, the combination and the final
// settings (recipe.Settle). It writes nothing; the create checks the settings and stores them.
// It needs what Suggest needs, and reads the primary, so that a recipe or a revision made just
// before is found.
func (s *Store) Start(ctx context.Context, in recipe.StartInput) (recipe.Started, error) {
	var none recipe.Started
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(recipe.Type(), errcode.Create, errcode.Unauthorized)
	}
	if err := in.Check(); err != nil {
		return none, err
	}
	v, err := s.Get(ctx, in.RecipeID)
	if err != nil {
		return none, err
	}
	if v.Kind != in.Kind {
		return none, errcode.NewEntity(recipe.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg("the recipe is not of the kind of the request")
	}
	read := suggestRead{
		s: s, in: in.SuggestInput, recipe: v, user: acting.ID, target: db.ReadPrimary,
		overlay: recipe.MergeInput{Request: in.Written, Values: in.Values, RevisionOnly: in.DeploymentID != nil},
	}
	if o := in.Owner; o != nil && *o != acting.ID {
		read.user, read.owner = *o, o
	}
	got, err := pipeline.Read(ctx, s.std.Pipeline, read)
	if err != nil {
		return none, err
	}
	return recipe.Settle(in, got)
}
