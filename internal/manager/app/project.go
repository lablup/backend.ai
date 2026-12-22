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
	// storage reads the storage group assignments the response of the REST tag lists.
	storage *storageGroupSlot
	deps    storeDeps
}

func (s *projectSlot) build(d storeDeps) error {
	storage, err := slotOf[*storageGroupSlot](d)
	if err != nil {
		return err
	}
	s.storage, s.deps = storage, d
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
	images, err := slotOf[*imageSlot](s.deps)
	if err != nil {
		// Every slot is built before mount runs, so a slot that is missing is a slot list that
		// leaves out an entity the projects tag needs.
		panic("mount the project tag: " + err.Error())
	}
	projectsrest.Mount(mux, baseURL, projectsrest.Stores{Ops: s.store, Storage: s.storage.store, Images: images.store, Export: s.deps.export}, v)
}

func (s *projectSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the project store is not built")
	}
	r.UseProjects(s.store)
	return nil
}
