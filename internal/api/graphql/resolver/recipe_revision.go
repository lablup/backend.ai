package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// recipeRevisionInput converts the input of a new revision. The configurations take their
// order from their place in the list; the settings are read with the kind of the recipe.
func recipeRevisionInput(ctx context.Context, in gen.AddRecipeRevisionInput) (recipe.RevisionInput, error) {
	out := recipe.RevisionInput{Unsupported: recipeUnsupported(in.UnsupportedDevices)}
	written := writtenInput(ctx)
	var err error
	if out.Common, err = recipeWrittenSettings(errcode.Update, written.field("commonSettings"), in.CommonSettings, "common: "); err != nil {
		return out, err
	}
	if out.Inputs, err = recipeInputs(errcode.Update, in.Inputs, written.field("inputs")); err != nil {
		return out, err
	}
	for i, c := range in.Configurations {
		g := recipe.RevisionConfiguration{Name: c.Name, Order: int32(i), Condition: recipeCondition(c.DeviceCondition)}
		if c.Settings != nil {
			if g.Settings, err = recipeWrittenSettings(errcode.Update, written.field("configurations").item(i).field("settings"), c.Settings, "configurations."+c.Name+": "); err != nil {
				return out, err
			}
		}
		out.Configurations = append(out.Configurations, g)
	}
	return out, nil
}

// recipeRevisionsOf searches the revisions of one recipe, one read for the page.
func (r *Resolver) recipeRevisionsOf(ctx context.Context, id recipeentity.RecipeID, filter *gen.RecipeRevisionFilter, orderBy []*gen.RecipeRevisionOrderBy, limit, offset *int) (*gen.RecipeRevisionPage, error) {
	ops, err := r.recipes()
	if err != nil {
		return nil, err
	}
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := recipe.RevisionSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = recipe.RevisionFilter{RevisionNumber: intFilter(filter.RevisionNumber), CreatedAt: timeFilter(filter.CreatedAt)}
	}
	for _, k := range orderBy {
		if k.RevisionNumber != nil {
			in.Order = append(in.Order, query.Order[recipe.RevisionOrderField]{Field: recipe.OrderRevisionNumber, Direction: orderDirection(*k.RevisionNumber)})
		}
	}
	res, err := ops.SearchRevisions(ctx, id, in)
	if err != nil {
		return nil, err
	}
	out := &gen.RecipeRevisionPage{Items: make([]*gen.RecipeRevision, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		if out.Items[i], err = recipeRevisionNode(id, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}
