package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	projectsrest "github.com/lablup/backend.ai/internal/api/rest/projects"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// projectSlot is the slot of the Project (REST tag projects).
type projectSlot struct {
	emptySlot
	store *projectstore.Store
}

func (s *projectSlot) build(d storeDeps) error {
	st, err := projectstore.New(projectstore.Deps{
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

func (s *projectSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	projectsrest.Mount(mux, baseURL, s.store, v)
}

func (s *projectSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the project store is not built")
	}
	r.UseProjects(s.store)
	return nil
}
