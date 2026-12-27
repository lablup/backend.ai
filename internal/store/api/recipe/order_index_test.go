package recipestore_test

import (
	"testing"

	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func TestRevisionSearchOrderIndexes(t *testing.T) {
	e := newEnv(t)
	spec, orders := recipestore.RevisionSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
