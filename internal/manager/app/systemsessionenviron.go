package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	systemsessionenvironsrest "github.com/lablup/backend.ai/internal/api/rest/systemsessionenvirons"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	systemsessionenvironstore "github.com/lablup/backend.ai/internal/store/api/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// systemSessionEnvironSlot is the slot of the SystemSessionEnviron (REST tag systemsessionenvirons).
type systemSessionEnvironSlot struct {
	emptySlot

	store *systemsessionenvironstore.Store
}

func (s *systemSessionEnvironSlot) build(d storeDeps) error {
	store, err := systemsessionenvironstore.New(systemsessionenvironstore.Deps{
		Pools: d.pools, Gate: d.gate, Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *systemSessionEnvironSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	systemsessionenvironsrest.Mount(mux, baseURL, s.store, v)
}

func (s *systemSessionEnvironSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the system session environ store is not built")
	}
	r.UseSystemSessionEnvirons(s.store)
	return nil
}
