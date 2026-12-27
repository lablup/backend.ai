package recipesrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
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
	return gen.CreateRecipe201JSONResponse(response(v)), nil
}

// GetRecipe reads one recipe.
func (h *Handler) GetRecipe(ctx context.Context, req gen.GetRecipeRequestObject) (gen.GetRecipeResponseObject, error) {
	v, err := h.ops.Recipes.Get(ctx, entity.NewID[recipeentity.Kind](req.RecipeId))
	if err != nil {
		return nil, err
	}
	return gen.GetRecipe200JSONResponse(response(v)), nil
}

// revision reads a revision of a recipe, current or not. One that does not exist and one of a
// recipe the caller may not read are refused alike.
func (h *Handler) revision(ctx context.Context, id uuid.UUID) (recipe.SavedRevision, error) {
	res, err := h.ops.Recipes.BulkGetRevisions(ctx, []recipeentity.RevisionID{entity.NewFieldID[recipeentity.RevisionKind](id)})
	if err != nil {
		return recipe.SavedRevision{}, err
	}
	if len(res.Failed) > 0 {
		return recipe.SavedRevision{}, res.Failed[0].Err
	}
	return res.Successes[0].Revision, nil
}

// GetRecipeRevision reads one revision of a recipe.
func (h *Handler) GetRecipeRevision(ctx context.Context, req gen.GetRecipeRevisionRequestObject) (gen.GetRecipeRevisionResponseObject, error) {
	v, err := h.revision(ctx, req.RecipeRevisionId)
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
	return gen.GetRecipeRevision200JSONResponse(out), nil
}

// GetRecipeRevisionConfigurations reads the run configurations of a revision.
func (h *Handler) GetRecipeRevisionConfigurations(ctx context.Context, req gen.GetRecipeRevisionConfigurationsRequestObject) (gen.GetRecipeRevisionConfigurationsResponseObject, error) {
	v, err := h.revision(ctx, req.RecipeRevisionId)
	if err != nil {
		return nil, err
	}
	settings := make([]recipe.Settings, len(v.Configurations))
	for i, c := range v.Configurations {
		settings[i] = c.Settings
	}
	readable, err := h.readable(ctx, settings, nil)
	if err != nil {
		return nil, err
	}
	out := gen.RecipeConfigurationList{Configurations: make([]gen.RecipeConfiguration, len(v.Configurations))}
	for i, c := range v.Configurations {
		if out.Configurations[i], err = configurationResponse(c, readable); err != nil {
			return nil, err
		}
	}
	return gen.GetRecipeRevisionConfigurations200JSONResponse(out), nil
}

// GetRecipeRevisionDeviceSupports reads the device statuses of a revision.
func (h *Handler) GetRecipeRevisionDeviceSupports(ctx context.Context, req gen.GetRecipeRevisionDeviceSupportsRequestObject) (gen.GetRecipeRevisionDeviceSupportsResponseObject, error) {
	v, err := h.revision(ctx, req.RecipeRevisionId)
	if err != nil {
		return nil, err
	}
	out := gen.RecipeDeviceSupportList{DeviceSupports: make([]gen.RecipeDeviceSupport, len(v.Supports))}
	for i, s := range v.Supports {
		out.DeviceSupports[i] = supportResponse(s)
	}
	return gen.GetRecipeRevisionDeviceSupports200JSONResponse(out), nil
}
