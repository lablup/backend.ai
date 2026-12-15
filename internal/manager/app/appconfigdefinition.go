package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	appconfigdefinitionsrest "github.com/lablup/backend.ai/internal/api/rest/appconfigdefinitions"
	"github.com/lablup/backend.ai/internal/api/validate"
	appconfigstore "github.com/lablup/backend.ai/internal/store/api/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// appConfigDefinitionSlot is the slot of the app config definition (REST tag appconfigdefinitions).
type appConfigDefinitionSlot struct {
	emptySlot
	store *appconfigstore.DefinitionStore
}

func (s *appConfigDefinitionSlot) build(d storeDeps) error {
	store, err := appconfigstore.New(appconfigstore.Deps{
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
	s.store = store
	return nil
}

func (s *appConfigDefinitionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	appconfigdefinitionsrest.Mount(mux, baseURL, s.store, v)
}

func (s *appConfigDefinitionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the app config definition store is not built")
	}
	r.UseAppConfigDefinitions(s.store)
	return nil
}
