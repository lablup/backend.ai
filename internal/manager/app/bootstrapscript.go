package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	bootstrapscriptsrest "github.com/lablup/backend.ai/internal/api/rest/bootstrapscripts"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	bootstrapscriptstore "github.com/lablup/backend.ai/internal/store/api/bootstrapscript"
)

// bootstrapScriptSlot is the slot of the BootstrapScript (REST tag bootstrapscripts).
type bootstrapScriptSlot struct {
	emptySlot

	store *bootstrapscriptstore.Store
}

func (s *bootstrapScriptSlot) build(d storeDeps) error {
	store, err := bootstrapscriptstore.New(bootstrapscriptstore.Deps{
		Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *bootstrapScriptSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	bootstrapscriptsrest.Mount(mux, baseURL, s.store, v)
}

func (s *bootstrapScriptSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the bootstrap script store is not built")
	}
	r.UseBootstrapScripts(s.store)
	return nil
}
