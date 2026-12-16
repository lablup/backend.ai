package app

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

// registries holds the entity extension registry of each entity kind (BEP-1096). An entity
// that adopts entity extensions adds a field with its registry, registers its built-in
// entity extensions in newRegistries and lists the registry in switchables, so the store of
// the enabled states loads and updates it. The scheduling profile has two: the schedulers and
// the agent selectors.
type registries struct {
	schedulingProfile schedulingprofile.Kinds
}

// newRegistries builds the registries and registers the built-in entity extensions of each.
func newRegistries() (registries, error) {
	kinds, err := schedulingprofile.NewKinds()
	if err != nil {
		return registries{}, fmt.Errorf("scheduling profile kinds: %w", err)
	}
	return registries{schedulingProfile: kinds}, nil
}

// switchables lists the registries the store of the enabled states keeps in step with the
// database.
func (r registries) switchables() []entityext.Switchable {
	return r.schedulingProfile.Switchables()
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
