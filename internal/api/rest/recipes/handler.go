package recipesrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops recipeapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops recipeapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateRecipe creates a recipe with its first revision.
func (h *Handler) CreateRecipe(ctx context.Context, req gen.CreateRecipeRequestObject) (gen.CreateRecipeResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.CreateRecipe201JSONResponse(out), nil
}

// GetRecipe reads one recipe with its current revision.
func (h *Handler) GetRecipe(ctx context.Context, req gen.GetRecipeRequestObject) (gen.GetRecipeResponseObject, error) {
	v, err := h.ops.Get(ctx, entity.NewID[recipeentity.Kind](req.RecipeId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.GetRecipe200JSONResponse(out), nil
}
