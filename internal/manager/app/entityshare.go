package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	entitysharesrest "github.com/lablup/backend.ai/internal/api/rest/entityshares"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitysharestore "github.com/lablup/backend.ai/internal/store/api/entityshare"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// entityShareSlot is the slot of the EntityShare (REST tag entityshares).
type entityShareSlot struct {
	emptySlot
	store *entitysharestore.Store
}

func (s *entityShareSlot) build(d storeDeps) error {
	store, err := entitysharestore.New(entitysharestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *entityShareSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	entitysharesrest.Mount(mux, baseURL, s.store, v)
}

func (s *entityShareSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the entity share store is not built")
	}
	r.UseEntityShares(s.store)
	return nil
}
