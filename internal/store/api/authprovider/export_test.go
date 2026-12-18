package authproviderstore

import (
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[authprovider.OrderField]) {
	return s.spec, s.orders
}

// FillerOf exposes the rows as the standard.Filler of the search, so a test asserts it.
func FillerOf(s *Store) standard.Filler[authprovider.Instance] { return s.rows }
