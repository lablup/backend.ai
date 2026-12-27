package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	recipesrest "github.com/lablup/backend.ai/internal/api/rest/recipes"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// recipeSlot is the slot of the Recipe (REST tag recipes).
type recipeSlot struct {
	emptySlot
	store   *recipestore.Store
	images  *imageSlot
	folders *vFolderSlot
}

func (s *recipeSlot) build(d storeDeps) error {
	st, err := recipestore.New(recipestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store = st
	if s.images, err = slotOf[*imageSlot](d); err != nil {
		return err
	}
	s.folders, err = slotOf[*vFolderSlot](d)
	return err
}

func (s *recipeSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	recipesrest.Mount(mux, baseURL, recipesrest.Ops{Recipes: s.store, Images: s.images.store, VFolders: s.folders.store}, v)
}

func (s *recipeSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the recipe store is not built")
	}
	r.UseRecipes(s.store)
	return nil
}
