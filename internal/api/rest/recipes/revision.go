package recipesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// AddRecipeRevision adds a revision to a recipe and makes it current.
func (h *Handler) AddRecipeRevision(ctx context.Context, req gen.AddRecipeRevisionRequestObject) (gen.AddRecipeRevisionResponseObject, error) {
	v, err := h.ops.Recipes.AddRevision(ctx, entity.NewID[recipeentity.Kind](req.RecipeId), revisionInput(*req.Body))
	if err != nil {
		return nil, err
	}
	readable, err := h.readable(ctx, []recipe.Settings{v.Common}, v.Inputs)
	if err != nil {
		return nil, err
	}
	out, err := revisionResponse(v, readable)
	if err != nil {
		return nil, err
	}
	return gen.AddRecipeRevision201JSONResponse(out), nil
}

// ActivateRecipeRevision makes a saved revision of a recipe current.
func (h *Handler) ActivateRecipeRevision(ctx context.Context, req gen.ActivateRecipeRevisionRequestObject) (gen.ActivateRecipeRevisionResponseObject, error) {
	v, err := h.ops.Recipes.ActivateRevision(ctx, entity.NewID[recipeentity.Kind](req.RecipeId),
		entity.NewFieldID[recipeentity.RevisionKind](req.Body.RevisionId))
	if err != nil {
		return nil, err
	}
	return gen.ActivateRecipeRevision200JSONResponse(response(v)), nil
}

// SearchRecipeRevisionsOfRecipe searches the revisions of one recipe.
func (h *Handler) SearchRecipeRevisionsOfRecipe(ctx context.Context, req gen.SearchRecipeRevisionsOfRecipeRequestObject) (gen.SearchRecipeRevisionsOfRecipeResponseObject, error) {
	var in recipe.RevisionSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = revisionSearchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.Filter, b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.Recipes.SearchRevisions(ctx, entity.NewID[recipeentity.Kind](req.RecipeId), in)
	if err != nil {
		return nil, err
	}
	// One read of the references of the whole page.
	var settings []recipe.Settings
	var inputs []recipe.Input
	for _, v := range res.Items {
		settings = append(settings, v.Common)
		inputs = append(inputs, v.Inputs...)
	}
	readable, err := h.readable(ctx, settings, inputs)
	if err != nil {
		return nil, err
	}
	out := gen.RecipeRevisionPage{Items: make([]gen.RecipeRevision, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		if out.Items[i], err = revisionResponse(v, readable); err != nil {
			return nil, err
		}
	}
	return gen.SearchRecipeRevisionsOfRecipe200JSONResponse(out), nil
}

// revisionInput converts the body of a new revision. The configurations take their order from
// their place in the list; the settings are read with the kind of the recipe.
func revisionInput(b gen.AddRecipeRevisionInput) recipe.RevisionInput {
	out := recipe.RevisionInput{
		Common: b.CommonSettings, Inputs: inputItems(b.Inputs), Unsupported: unsupportedDevices(b.UnsupportedDevices),
	}
	for i, c := range b.Configurations {
		g := recipe.RevisionConfiguration{Name: c.Name, Order: int32(i), Condition: condition(c.DeviceCondition)}
		if c.Settings != nil {
			g.Settings = *c.Settings
		}
		out.Configurations = append(out.Configurations, g)
	}
	return out
}

func revisionSearchInput(args pageinput.Args, filter *gen.RecipeRevisionFilter, orderBy *[]gen.RecipeRevisionOrderBy) (recipe.RevisionSearchInput, error) {
	var in recipe.RevisionSearchInput
	page, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page = page
	if filter != nil {
		in.Filter = recipe.RevisionFilter{
			RevisionNumber: restfilter.Int((*restfilter.IntInput)(filter.RevisionNumber)),
			CreatedAt:      restfilter.DateTime((*restfilter.DateTimeInput)(filter.CreatedAt)),
		}
	}
	if orderBy == nil {
		return in, nil
	}
	invalid := func(msg string) error {
		return errcode.NewEntity(recipe.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
	}
	for _, k := range *orderBy {
		if k.RevisionNumber == nil {
			continue
		}
		d, err := restfilter.Direction(invalid, *k.RevisionNumber)
		if err != nil {
			return in, err
		}
		in.Order = append(in.Order, query.Order[recipe.RevisionOrderField]{Field: recipe.OrderRevisionNumber, Direction: d})
	}
	return in, nil
}
