package app

import (
	"errors"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// recipeSlot is the slot of the Recipe.
type recipeSlot struct {
	emptySlot
	store *recipestore.Store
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
	return nil
}

func (s *recipeSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the recipe store is not built")
	}
	r.UseRecipes(s.store)
	return nil
}
