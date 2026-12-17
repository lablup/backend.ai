package notificationrulestore

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[notificationrule.OrderField]) {
	return s.spec, s.orders
}

// DeliveriesStatementOf returns the statement of the search that Deliveries runs for the rule and
// the input, to check its plan.
func DeliveriesStatementOf(s *Store, rule entity.NotificationRuleID, in notificationrule.DeliveryInput) (search.Statement, error) {
	return s.deliverySpec.Statement(deliveriesRead{s: s, rule: rule, in: in}.query())
}
