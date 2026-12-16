package storagebackendstore

import (
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map of the backends to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[storagebackend.OrderField]) {
	return s.backendSpec, s.backendOrder
}

// TypeSpecOf exposes the search Spec and the order map of the backend types to the tests.
func TypeSpecOf(s *Store) (*search.Spec, search.OrderMap[storagebackend.OrderField]) {
	return s.typeSpec, s.typeOrder
}
