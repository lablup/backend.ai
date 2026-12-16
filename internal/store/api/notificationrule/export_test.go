package notificationrulestore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/entity"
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

// DeliveriesStatementOf returns the statement of the search that Deliveries runs for the rule and
// the input, to check its plan.
func DeliveriesStatementOf(s *Store, rule entity.NotificationRuleID, in notificationrule.DeliveryInput) (search.Statement, error) {
	return s.deliverySpec.Statement(deliveriesRead{s: s, rule: rule, in: in}.query())
}
