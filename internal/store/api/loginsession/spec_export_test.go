package loginsessionstore

import (
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[loginsession.OrderField]) {
	return s.spec, s.orders
}
