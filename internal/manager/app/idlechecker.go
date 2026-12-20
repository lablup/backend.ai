package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	idlecheckersrest "github.com/lablup/backend.ai/internal/api/rest/idlecheckers"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	idlecheckerstore "github.com/lablup/backend.ai/internal/store/api/idlechecker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// idleCheckerSlot is the slot of the IdleChecker (REST tag idle-checkers).
type idleCheckerSlot struct {
	emptySlot
	store *idlecheckerstore.Store
}

func (s *idleCheckerSlot) build(d storeDeps) error {
	reg, err := idleCheckerRegistry(d.registries)
	if err != nil {
		return err
	}
	store, err := idlecheckerstore.New(idlecheckerstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Registry:  reg,
		Lister:    d.entityExt,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *idleCheckerSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	idlecheckersrest.Mount(mux, baseURL, s.store, v)
}

func (s *idleCheckerSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the idle checker store is not built")
	}
	r.UseIdleCheckers(s.store)
	return nil
}

// idleCheckerRegistry returns the registry of the idle checker from the list the slots read in
// storeDeps.registries.
func idleCheckerRegistry(list []entityext.Switchable) (*entityext.Registry[idlechecker.Spec], error) {
	for _, s := range list {
		if reg, ok := s.(*entityext.Registry[idlechecker.Spec]); ok {
			return reg, nil
		}
	}
	return nil, errors.New("the idle checker registry is not registered")
}
