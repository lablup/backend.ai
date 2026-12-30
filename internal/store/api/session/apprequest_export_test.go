package sessionstore

import (
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// AppRequestSearchOf is the search of the app requests, for a check of its query plans.
func AppRequestSearchOf(s *Store) (*search.Spec, search.OrderMap[session.AppRequestOrderField]) {
	return s.appRequestSpec, s.appRequestOrders
}
