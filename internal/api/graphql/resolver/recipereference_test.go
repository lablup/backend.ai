package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/imageapi"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

type savedRecipes struct {
	recipeapi.Ops
	found []recipe.Recipe
}

func (o savedRecipes) BulkGet(context.Context, []recipeentity.RecipeID) (query.Partial[recipeentity.RecipeID, recipe.Recipe], error) {
	return query.Partial[recipeentity.RecipeID, recipe.Recipe]{Successes: o.found}, nil
}

// countedImages and countedFolders count the bulk reads of the node loaders.
type countedImages struct {
	imageapi.Ops
	reads atomic.Int64
}

func (o *countedImages) BulkGet(_ context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	o.reads.Add(1)
	out := query.Partial[entity.ImageID, image.Image]{}
	for _, id := range ids {
		out.Successes = append(out.Successes, image.Image{ID: id})
	}
	return out, nil
}

type countedFolders struct {
	vfolderapi.Ops
	reads atomic.Int64
}

func (o *countedFolders) BulkGet(_ context.Context, ids []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	o.reads.Add(1)
	out := query.Partial[entity.VFolderID, vfolder.VFolder]{}
	for _, id := range ids {
		out.Successes = append(out.Successes, vfolder.VFolder{ID: id})
	}
	return out, nil
}

func imageSettings() *recipe.SessionSettings {
	ref := recipe.NewReference(uuid.Must(uuid.NewV7()))
	return &recipe.SessionSettings{GroupValues: recipe.GroupValues{ImageID: &ref}}
}

// The images and default folders of several recipes are each read in one bulk get.
func TestRecipeReferencesAreOneBulkReadPerType(t *testing.T) {
	var found []recipe.Recipe
	var ids []string
	for range 3 {
		id := entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7()))
		folder := recipe.NewReference(uuid.Must(uuid.NewV7()))
		destination := "/data"
		found = append(found, recipe.Recipe{ID: id, Revision: recipe.SavedRevision{
			Common: imageSettings(),
			Inputs: []recipe.Input{{
				Name: "data", Type: recipe.InputVFolder, DefaultVFolderID: &folder,
				Target: recipe.Target{MountDestination: &destination},
			}},
			Configurations: []recipe.SavedConfiguration{
				{Configuration: recipe.Configuration{Name: "a", Settings: imageSettings()}},
				{Configuration: recipe.Configuration{Name: "b", Settings: imageSettings()}},
			},
		}})
		ids = append(ids, compat.EncodeID("Recipe", id))
	}
	images, folders := &countedImages{}, &countedFolders{}
	res := &resolver.Resolver{}
	res.UseRecipes(savedRecipes{found: found})
	res.UseImages(images)
	res.UseVFolders(folders)
	res.Options.NodeWait = 200 * time.Millisecond
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	const q = `query($ids: [ID!]!) { nodes(ids: $ids) { ... on Recipe { currentRevision {
		images { image { entityId } } inputs { defaultVfolder { entityId } } configurations { images { image { entityId } } } } } } }`
	body, err := json.Marshal(map[string]any{"query": q, "variables": map[string]any{"ids": ids}})
	require.NoError(t, err)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.NotContains(t, w.Body.String(), `"errors"`)
	// Each recipe answers three images and one folder.
	require.Equal(t, 12, strings.Count(w.Body.String(), `"entityId"`), w.Body.String())
	require.Equal(t, int64(1), images.reads.Load())
	require.Equal(t, int64(1), folders.reads.Load())
}
