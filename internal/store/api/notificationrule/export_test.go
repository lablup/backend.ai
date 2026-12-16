package notificationrulestore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by name and
// by updated_at: no index serves them, and the table holds a few rows.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[notificationrule.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, notificationrule.OrderName)
	delete(m, notificationrule.OrderUpdatedAt)
	return s.spec, m
}
