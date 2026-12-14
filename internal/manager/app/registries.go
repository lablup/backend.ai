package app

import "github.com/lablup/backend.ai/internal/domain/entityext"

// registries holds the entity extension registry of each entity kind (BEP-1096). An entity
// that adopts entity extensions adds a field with its registry, registers its built-in
// entity extensions in newRegistries and lists the registry in switchables, so the store of
// the enabled states loads and updates it. No entity has one yet.
type registries struct{}

// newRegistries builds the registries and registers the built-in entity extensions of each.
func newRegistries() (registries, error) {
	return registries{}, nil
}

// switchables lists the registries the store of the enabled states keeps in step with the
// database.
func (registries) switchables() []entityext.Switchable {
	return []entityext.Switchable{}
}
