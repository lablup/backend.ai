package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	loginclienttypesrest "github.com/lablup/backend.ai/internal/api/rest/loginclienttypes"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	loginclienttypestore "github.com/lablup/backend.ai/internal/store/api/loginclienttype"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// loginClientTypeSlot is the slot of the LoginClientType (REST tag loginclienttypes).
type loginClientTypeSlot struct {
	emptySlot
	store *loginclienttypestore.Store
}

func (s *loginClientTypeSlot) build(d storeDeps) error {
	store, err := loginclienttypestore.New(loginclienttypestore.Deps{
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

func (s *loginClientTypeSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	loginclienttypesrest.Mount(mux, baseURL, s.store, v)
}

func (s *loginClientTypeSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the login client type store is not built")
	}
	r.UseLoginClientTypes(s.store)
	return nil
}
