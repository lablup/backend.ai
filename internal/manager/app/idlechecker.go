package app

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	idlecheckersrest "github.com/lablup/backend.ai/internal/api/rest/idlecheckers"
	"github.com/lablup/backend.ai/internal/api/validate"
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
	store, err := idlecheckerstore.New(idlecheckerstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Registry:  d.regs.idleChecker,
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
	r.UseIdleCheckers(s.store)
	return nil
}
