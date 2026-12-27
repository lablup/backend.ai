package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// recipeSearchInput reads the page and the order arguments of a search.
func recipeSearchInput(ctx context.Context, orderBy []*gen.RecipeOrderBy, limit, offset *int) (recipe.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return recipe.SearchInput{}, err
	}
	return recipe.SearchInput{Page: page, Skip: pageSkip(ctx), Order: recipeOrders(orderBy)}, nil
}

func recipeOrders(keys []*gen.RecipeOrderBy) []query.Order[recipe.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[recipe.OrderField], 0, len(keys))
	add := func(field recipe.OrderField, d gen.OrderDirection) {
		out = append(out, query.Order[recipe.OrderField]{Field: field, Direction: orderDirection(d)})
	}
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			add(recipe.OrderCreatedAt, *k.CreatedAt)
		case k.UpdatedAt != nil:
			add(recipe.OrderUpdatedAt, *k.UpdatedAt)
		case k.Name != nil:
			add(recipe.OrderName, *k.Name)
		}
	}
	return out
}

// recipeScopes converts the scope of a scoped search.
func recipeScopes(s gen.RecipeScope) []recipe.SearchScope {
	out := make([]recipe.SearchScope, 0, len(s.ProjectIds)+len(s.UserIds))
	for _, id := range s.ProjectIds {
		out = append(out, recipe.ProjectSearchScope(entity.NewID[entity.ProjectKind](id)))
	}
	for _, id := range s.UserIds {
		out = append(out, recipe.UserSearchScope(entity.NewID[entity.UserKind](id)))
	}
	return out
}

// recipeFields are the fields of the filters of the admin and the scoped search.
type recipeFields gen.RecipeFilter

func (f recipeFields) filter() recipe.Filter {
	out := recipe.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), ProjectID: uuidFilter(f.ProjectID), UserID: uuidFilter(f.UserID),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if k := f.Kind; k != nil {
		out.Kind = enumFilter[gen.RecipeKind, recipe.Kind](k.Equals, k.NotEquals, k.In, k.NotIn)
	}
	if s := f.ScopeType; s != nil {
		out.ScopeType = enumFilter[gen.RecipeScopeType, recipe.ScopeType](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.RecipeState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

func adminRecipeFilter(f *gen.AdminRecipeFilter) recipe.Filter {
	out := recipeFields{
		EntityID: f.EntityID, Name: f.Name, Kind: f.Kind, ScopeType: f.ScopeType, ProjectID: f.ProjectID, UserID: f.UserID,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}.filter()
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And, out.Or, out.Not = nestedRecipeFilters(f.And, adminRecipeFilter), nestedRecipeFilters(f.Or, adminRecipeFilter), nestedRecipeFilters(f.Not, adminRecipeFilter)
	return out
}

func scopedRecipeFilter(f *gen.ScopedRecipeFilter) recipe.Filter {
	out := recipeFields{
		EntityID: f.EntityID, Name: f.Name, Kind: f.Kind, ScopeType: f.ScopeType, ProjectID: f.ProjectID, UserID: f.UserID,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}.filter()
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And, out.Or, out.Not = nestedRecipeFilters(f.And, scopedRecipeFilter), nestedRecipeFilters(f.Or, scopedRecipeFilter), nestedRecipeFilters(f.Not, scopedRecipeFilter)
	return out
}

func nestedRecipeFilters[F any](list []*F, convert func(*F) recipe.Filter) []recipe.Filter {
	if list == nil {
		return nil
	}
	out := make([]recipe.Filter, len(list))
	for i, f := range list {
		out[i] = convert(f)
	}
	return out
}

func recipePage(res query.Result[recipe.Recipe]) (*gen.RecipePage, error) {
	out := &gen.RecipePage{Items: make([]*gen.Recipe, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		node, err := recipeNode(v)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, node)
	}
	return out, nil
}
