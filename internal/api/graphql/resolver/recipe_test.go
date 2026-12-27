package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// oneRecipe is an Ops that answers one recipe.
type oneRecipe struct {
	recipeapi.Ops
	item recipe.Recipe
}

func (f oneRecipe) Get(context.Context, recipeentity.RecipeID) (recipe.Recipe, error) {
	return f.item, nil
}

// countedModels counts the bulk gets of the device models and the ids they name.
type countedModels struct {
	deviceModels
	calls, ids int
}

func (f *countedModels) BulkGet(_ context.Context, ids []devicemodelentity.DeviceModelID) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	f.calls++
	f.ids += len(ids)
	var out query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel]
	for _, id := range ids {
		out.Successes = append(out.Successes, devicemodel.DeviceModel{ID: id, DisplayName: "H100", Memory: "1"})
	}
	return out, nil
}

func TestTheDeviceModelsOfAConditionAreReadInOneCall(t *testing.T) {
	model := func() devicemodelentity.DeviceModelID {
		return entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	}
	id := entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7()))
	item := recipe.Recipe{ID: id, Revision: recipe.SavedRevision{
		Common: &recipe.SessionSettings{},
		Configurations: []recipe.SavedConfiguration{{Configuration: recipe.Configuration{
			Name: "h100", Settings: &recipe.SessionSettings{},
			Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{model(), model(), model()}},
		}}},
	}}
	models := &countedModels{}
	root := &resolver.Resolver{}
	root.UseRecipes(oneRecipe{item: item})
	root.UseDeviceModels(models)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
	body, err := json.Marshal(map[string]any{"query": `{ recipe(id: "` + id.String() + `") {
		currentRevision { configurations { deviceCondition { deviceModels { displayName } } } } } }`})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := strings.Count(rec.Body.String(), `"displayName":"H100"`); got != 3 {
		t.Fatalf("%d device models in %s", got, rec.Body)
	}
	if models.calls != 1 || models.ids != 3 {
		t.Errorf("%d calls with %d ids, want 1 with 3", models.calls, models.ids)
	}
}
