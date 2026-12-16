package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessiontemplatesrest "github.com/lablup/backend.ai/internal/api/rest/sessiontemplates"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sessiontemplatestore "github.com/lablup/backend.ai/internal/store/api/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// sessionTemplateSlot is the slot of the SessionTemplate (REST tag sessiontemplates). The
// session slot reads its store to create a session from a template.
type sessionTemplateSlot struct {
	emptySlot
	store *sessiontemplatestore.Store
}

func (s *sessionTemplateSlot) build(d storeDeps) error {
	st, err := sessiontemplatestore.New(sessiontemplatestore.Deps{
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

func (s *sessionTemplateSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	sessiontemplatesrest.Mount(mux, baseURL, s.store, v)
}

func (s *sessionTemplateSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the session template store is not built")
	}
	r.UseSessionTemplates(s.store)
	return nil
}
