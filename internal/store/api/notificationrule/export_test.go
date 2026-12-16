package notificationrulestore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by name and
// by updated_at: no index serves them, and the table holds a few rows. They need the indexes
// (name, id) and (updated_at, id) on the table; a migration adds them when the table grows.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[notificationrule.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, notificationrule.OrderName)
	delete(m, notificationrule.OrderUpdatedAt)
	return s.spec, m
}

// DeliverySpecOf exposes the search Spec of the deliveries, to check the plan of its statement.
func DeliverySpecOf(s *Store) *search.Spec { return s.deliverySpec }
