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
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// ImageReader reads images under the READ of each, as the Image nodes of GraphQL.
type ImageReader interface {
	BulkGet(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error)
}

// VFolderReader reads virtual folders under the READ of each, as the VFolder nodes of GraphQL.
type VFolderReader interface {
	BulkGet(ctx context.Context, ids []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error)
}

// Ops are the operations the tag runs.
type Ops struct {
	Recipes recipeapi.Ops
	// Images and VFolders tell which references of a recipe the caller may read.
	Images   ImageReader
	VFolders VFolderReader
}

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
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
	v, err := h.ops.Recipes.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.answer(ctx, v)
	if err != nil {
		return nil, err
	}
	return gen.CreateRecipe201JSONResponse(out), nil
}

// GetRecipe reads one recipe with its current revision.
func (h *Handler) GetRecipe(ctx context.Context, req gen.GetRecipeRequestObject) (gen.GetRecipeResponseObject, error) {
	v, err := h.ops.Recipes.Get(ctx, entity.NewID[recipeentity.Kind](req.RecipeId))
	if err != nil {
		return nil, err
	}
	out, err := h.answer(ctx, v)
	if err != nil {
		return nil, err
	}
	return gen.GetRecipe200JSONResponse(out), nil
}
