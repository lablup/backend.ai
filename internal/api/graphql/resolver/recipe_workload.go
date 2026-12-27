package resolver

import (
	"context"
	"slices"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
)

// workloadRecipe is what a workload shows of the recipe it started from: the recipe and the
// revision it started from, which may no longer be the current one.
type workloadRecipe struct {
	recipe   *gen.Recipe
	revision *gen.RecipeRevision
}

// workloadRecipeLoader reads the workloadRecipe of each revision the fields of one request ask
// for, in one bulk get.
type workloadRecipeLoader = dataloadgen.Loader[recipeentity.RevisionID, workloadRecipe]

func newWorkloadRecipeLoader(r *Resolver, opts ...dataloadgen.Option) *workloadRecipeLoader {
	return dataloadgen.NewLoader(r.workloadRecipeBatch, opts...)
}

// workloadRecipeBatch reads the revisions of the keys. A revision that is missing or whose
// recipe the acting user cannot read is the zero value and no error.
func (r *Resolver) workloadRecipeBatch(ctx context.Context, keys []recipeentity.RevisionID) ([]workloadRecipe, []error) {
	ops, err := r.recipes()
	if err != nil {
		return nil, []error{err}
	}
	res, err := ops.BulkGetRevisions(ctx, keys)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[recipeentity.RevisionID]workloadRecipe, len(res.Successes))
	for _, v := range res.Successes {
		node, err := recipeNode(v.Recipe)
		if err != nil {
			return nil, []error{err}
		}
		revision, err := recipeRevisionNode(v.Recipe.ID, v.Revision)
		if err != nil {
			return nil, []error{err}
		}
		found[v.Revision.ID] = workloadRecipe{recipe: node, revision: revision}
	}
	out := make([]workloadRecipe, len(keys))
	for i, k := range keys {
		out[i] = found[k]
	}
	return out, nil
}

// workloadRecipeOf is the workloadRecipe of a workload, the zero value and no read for one that
// started from no recipe.
func (r *Resolver) workloadRecipeOf(ctx context.Context, s recipeentity.Source) (workloadRecipe, error) {
	if s.RevisionID == nil {
		return workloadRecipe{}, nil
	}
	return r.loadersOf(ctx).workloadRecipes.Load(ctx, *s.RevisionID)
}

func (r *Resolver) recipeOfWorkload(ctx context.Context, s recipeentity.Source) (*gen.Recipe, error) {
	v, err := r.workloadRecipeOf(ctx, s)
	return v.recipe, err
}

func (r *Resolver) recipeRevisionOfWorkload(ctx context.Context, s recipeentity.Source) (*gen.RecipeRevision, error) {
	v, err := r.workloadRecipeOf(ctx, s)
	return v.revision, err
}

func (r *Resolver) recipeConfigurationOfWorkload(ctx context.Context, s recipeentity.Source) (*gen.RecipeConfiguration, error) {
	v, err := r.workloadRecipeOf(ctx, s)
	if err != nil || v.revision == nil || s.ConfigurationID == nil {
		return nil, err
	}
	id := s.ConfigurationID.UUID()
	i := slices.IndexFunc(v.revision.Configurations, func(c *gen.RecipeConfiguration) bool { return c.FieldID == id })
	if i < 0 {
		return nil, nil
	}
	return v.revision.Configurations[i], nil
}
