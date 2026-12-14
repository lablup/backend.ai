package app

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// registries holds the entity extension registry of each entity kind (BEP-1096). An entity
// that adopts entity extensions adds a field with its registry, registers its built-in
// entity extensions in newRegistries and lists the registry in switchables, so the store of
// the enabled states loads and updates it.
type registries struct {
	containerRegistry *entityext.Registry[containerregistry.Spec]
}

// newRegistries builds the registries and registers the built-in entity extensions of each.
func newRegistries() (registries, error) {
	cr := entityext.NewRegistry[containerregistry.Spec](containerregistry.Kind)
	if err := containerregistry.Register(cr); err != nil {
		return registries{}, fmt.Errorf("register the container registry entity extensions: %w", err)
	}
	return registries{containerRegistry: cr}, nil
}

// switchables lists the registries the store of the enabled states keeps in step with the
// database.
func (r registries) switchables() []entityext.Switchable {
	return []entityext.Switchable{r.containerRegistry}
}
