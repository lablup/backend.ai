package app

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	schedulingprofilesrest "github.com/lablup/backend.ai/internal/api/rest/schedulingprofiles"
	"github.com/lablup/backend.ai/internal/api/schedulingprofileapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	schedulingprofilestore "github.com/lablup/backend.ai/internal/store/api/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// schedulingProfileSlot is the slot of the SchedulingProfile (REST tag scheduling-profiles).
type schedulingProfileSlot struct {
	emptySlot
	store *schedulingprofilestore.Store
}

func (s *schedulingProfileSlot) build(d storeDeps) error {
	kinds, err := schedulingProfileKinds(d.registries)
	if err != nil {
		return err
	}
	store, err := schedulingprofilestore.New(schedulingprofilestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
		Kinds:     kinds,
		Lists:     d.entityExt,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *schedulingProfileSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	schedulingprofilesrest.Mount(mux, baseURL, schedulingprofileapi.Stores{SchedulingProfiles: s.store}, v)
}

func (s *schedulingProfileSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the scheduling profile store is not built")
	}
	r.UseSchedulingProfiles(s.store)
	return nil
}

// schedulingProfileKinds returns the registries of the scheduling profile from the list the
// slots read in storeDeps.registries, by the kind of each.
func schedulingProfileKinds(list []entityext.Switchable) (schedulingprofile.Kinds, error) {
	var kinds schedulingprofile.Kinds
	for _, s := range list {
		reg, ok := s.(*entityext.Registry[schedulingprofile.KindSpec])
		if !ok {
			continue
		}
		switch reg.Kind() {
		case schedulingprofile.SchedulerKind:
			kinds.Schedulers = reg
		case schedulingprofile.AgentSelectorKind:
			kinds.AgentSelectors = reg
		}
	}
	if kinds.Schedulers == nil || kinds.AgentSelectors == nil {
		return kinds, fmt.Errorf("the scheduler and agent selector registries are not registered")
	}
	return kinds, nil
}
