package resolver_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/api/metricpresetcategoryapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
)

// fakeCategories answers a category for every id.
type fakeCategories struct{ metricpresetcategoryapi.Ops }

func (fakeCategories) BulkGet(_ context.Context, ids []entity.MetricPresetCategoryID) (query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory], error) {
	var out query.Partial[entity.MetricPresetCategoryID, metricpresetcategory.MetricPresetCategory]
	for _, id := range ids {
		out.Successes = append(out.Successes, metricpresetcategory.MetricPresetCategory{ID: id, Name: id.String()})
	}
	return out, nil
}

func (fakeCategories) PublicSearch(context.Context, metricpresetcategory.SearchInput) (query.Result[metricpresetcategory.MetricPresetCategory], error) {
	out := query.Result[metricpresetcategory.MetricPresetCategory]{Total: 2}
	for range 2 {
		id := entity.NewID[entity.MetricPresetCategoryKind](uuid.Must(uuid.NewV7()))
		out.Items = append(out.Items, metricpresetcategory.MetricPresetCategory{ID: id, Name: id.String()})
	}
	return out, nil
}

// fakePresets counts the lists and answers one preset named after its category.
type fakePresets struct {
	metricpresetapi.Ops
	lists atomic.Int64
}

func (f *fakePresets) ListByCategory(_ context.Context, in metricpreset.CategoryListInput) ([]metricpreset.CategoryList, error) {
	f.lists.Add(1)
	var out []metricpreset.CategoryList
	for _, id := range in.Categories {
		out = append(out, metricpreset.CategoryList{
			CategoryID: id,
			Page:       query.Result[metricpreset.MetricPreset]{Items: []metricpreset.MetricPreset{{Name: id.String()}}, Total: 1},
		})
	}
	return out, nil
}

// The `presets` fields of the categories of one request are one list.
func TestPresetsOfCategoriesAreOneListPerRequest(t *testing.T) {
	env := domainstoretest.New(t, migrationtest.New(t))
	res, err := resolver.New(domainapi.Stores{Domains: env.Store, Registries: env.Store.Registries()}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	presets := &fakePresets{}
	res.MetricPresets, res.MetricPresetCategories = presets, fakeCategories{}
	res.Options.NodeWait = 100 * time.Millisecond
	a := &api{env: env, h: resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)}

	const q = `{ publicMetricPresetCategories { items { presets { items { name } } } } }`
	r := a.admin(t, q, nil)
	wantOK(t, r)
	if got := presets.lists.Load(); got != 1 {
		t.Errorf("preset lists = %d, want 1", got)
	}
}
