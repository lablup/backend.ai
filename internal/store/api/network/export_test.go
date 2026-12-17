package networkstore

import (
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[network.OrderField]) { return s.spec, s.orders }

// RowsOf exposes the rows the standard operations see.
func RowsOf(s *Store) any { return s.rows }
