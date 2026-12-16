package runtimevariantstore

import (
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// VariantSpecOf exposes the search Spec and the order map of the runtime variants to the tests.
func VariantSpecOf(s *VariantStore) (*search.Spec, search.OrderMap[runtimevariant.VariantOrderField]) {
	return s.spec, s.orders
}

// PresetSpecOf exposes the search Spec and the order map of the presets to the tests.
func PresetSpecOf(s *PresetStore) (*search.Spec, search.OrderMap[runtimevariant.PresetOrderField]) {
	return s.spec, s.orders
}
