package appconfigstore

import (
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// DefinitionSpecOf exposes the search Spec and the order map of the definition to the tests.
func DefinitionSpecOf(s *DefinitionStore) (*search.Spec, search.OrderMap[appconfig.DefinitionOrderField]) {
	return s.spec, s.orders
}

// AllowListSpecOf exposes the search Spec and the order map of the allow list item to the tests.
func AllowListSpecOf(s *AllowListStore) (*search.Spec, search.OrderMap[appconfig.AllowListItemOrderField]) {
	return s.spec, s.orders
}

// FragmentSpecOf exposes the search Spec and the order map of the fragment to the tests.
func FragmentSpecOf(s *FragmentStore) (*search.Spec, search.OrderMap[appconfig.FragmentOrderField]) {
	return s.spec, s.orders
}
