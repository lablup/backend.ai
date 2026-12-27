package recipesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// AdminSearchRecipes reads one page of recipes.
func (h *Handler) AdminSearchRecipes(ctx context.Context, req gen.AdminSearchRecipesRequestObject) (gen.AdminSearchRecipesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = adminFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.Recipes.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchRecipes200JSONResponse(page(res)), nil
}

// ScopedSearchRecipes reads one page of the recipes of projects and users.
func (h *Handler) ScopedSearchRecipes(ctx context.Context, req gen.ScopedSearchRecipesRequestObject) (gen.ScopedSearchRecipesResponseObject, error) {
	b := req.Body
	in, err := scopedInput(b.Filter, b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.Recipes.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchRecipes200JSONResponse(page(res)), nil
}

// MySearchRecipes reads one page of the recipes of the caller.
func (h *Handler) MySearchRecipes(ctx context.Context, req gen.MySearchRecipesRequestObject) (gen.MySearchRecipesResponseObject, error) {
	b := req.Body
	in, err := scopedInput(b.Filter, b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.Recipes.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchRecipes200JSONResponse(page(res)), nil
}

// PublicSearchRecipes reads one page of the public recipes.
func (h *Handler) PublicSearchRecipes(ctx context.Context, req gen.PublicSearchRecipesRequestObject) (gen.PublicSearchRecipesResponseObject, error) {
	b := req.Body
	in, err := scopedInput(b.Filter, b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.Recipes.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.PublicSearchRecipes200JSONResponse(page(res)), nil
}

func page(res query.Result[recipe.Recipe]) gen.RecipePage {
	out := gen.RecipePage{Items: make([]gen.Recipe, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

// scopedInput reads a search whose filter is the one of the scoped and public searches.
func scopedInput(filter *gen.ScopedRecipeFilter, limit, offset *int, orderBy *[]gen.RecipeOrderBy) (recipe.SearchInput, error) {
	in, err := searchInput(limit, offset, orderBy)
	if err != nil || filter == nil {
		return in, err
	}
	in.Filter, err = scopedFilter(*filter)
	return in, err
}

func searchInput(limit, offset *int, orderBy *[]gen.RecipeOrderBy) (recipe.SearchInput, error) {
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return recipe.SearchInput{}, err
	}
	in := recipe.SearchInput{Page: p}
	if orderBy != nil {
		in.Order, err = orders(*orderBy)
	}
	return in, err
}

func orders(keys []gen.RecipeOrderBy) ([]query.Order[recipe.OrderField], error) {
	out := make([]query.Order[recipe.OrderField], 0, len(keys))
	for _, k := range keys {
		var field recipe.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = recipe.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = recipe.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = recipe.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(recipeapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[recipe.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func scopes(s gen.RecipeScope) []recipe.SearchScope {
	var out []recipe.SearchScope
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, recipe.ProjectSearchScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, recipe.UserSearchScope(entity.NewID[entity.UserKind](id)))
		}
	}
	return out
}

// filterFields are the fields of the filters of the admin and the scoped search.
type filterFields struct {
	Id        *gen.UUIDFilter
	Name      *gen.StringFilter
	Kind      *gen.RecipeKindEnumFilter
	ScopeType *gen.RecipeScopeTypeEnumFilter
	ProjectId *gen.UUIDFilter
	UserId    *gen.UUIDFilter
	State     *gen.RecipeStateEnumFilter
	CreatedAt *gen.DateTimeFilter
	UpdatedAt *gen.DateTimeFilter
	Labels    *gen.EntityLabelRelationFilter
}

func (f filterFields) filter() (recipe.Filter, error) {
	out := recipe.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		ProjectID: restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		UserID:    restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Labels:    labels(f.Labels),
	}
	var err error
	if k := f.Kind; k != nil {
		out.Kind, err = restfilter.EnumFilter[gen.RecipeKind, recipe.Kind](recipeapi.InvalidFilter, (*restfilter.EnumInput[gen.RecipeKind])(k))
		if err != nil {
			return out, err
		}
	}
	if s := f.ScopeType; s != nil {
		out.ScopeType, err = restfilter.EnumFilter[gen.RecipeScopeType, recipe.ScopeType](recipeapi.InvalidFilter, (*restfilter.EnumInput[gen.RecipeScopeType])(s))
		if err != nil {
			return out, err
		}
	}
	if s := f.State; s != nil {
		out.State, err = restfilter.EnumFilter[gen.RecipeState, lifecycle.State](recipeapi.InvalidFilter, (*restfilter.EnumInput[gen.RecipeState])(s))
	}
	return out, err
}

func adminFilter(f gen.AdminRecipeFilter) (recipe.Filter, error) {
	out, err := filterFields{
		Id: f.Id, Name: f.Name, Kind: f.Kind, ScopeType: f.ScopeType, ProjectId: f.ProjectId, UserId: f.UserId,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Labels: f.Labels,
	}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, adminFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, adminFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, adminFilter)
	return out, err
}

func scopedFilter(f gen.ScopedRecipeFilter) (recipe.Filter, error) {
	out, err := filterFields{
		Id: f.Id, Name: f.Name, Kind: f.Kind, ScopeType: f.ScopeType, ProjectId: f.ProjectId, UserId: f.UserId,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Labels: f.Labels,
	}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

func nested[F any](list *[]F, convert func(F) (recipe.Filter, error)) ([]recipe.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]recipe.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	one := func(l *gen.EntityLabelFilter) *restfilter.LabelInput {
		if l == nil {
			return nil
		}
		return &restfilter.LabelInput{
			CreatedAt:  (*restfilter.DateTimeInput)(l.CreatedAt),
			EntityID:   (*restfilter.UUIDInput)(l.EntityId),
			EntityType: (*restfilter.StringInput)(l.EntityType),
			ID:         (*restfilter.UUIDInput)(l.Id),
			Key:        (*restfilter.StringInput)(l.Key),
			UpdatedAt:  (*restfilter.DateTimeInput)(l.UpdatedAt),
			Value:      (*restfilter.StringInput)(l.Value),
		}
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{Every: one(f.Every), Exists: f.Exists, None: one(f.None), Some: one(f.Some)})
}
