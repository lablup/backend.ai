package resolver

import "testing"

// A search without orderBy passes a nil order, which the store reads as the default order. An
// empty list would be refused.
func TestNoOrderByGivesTheDefaultOrder(t *testing.T) {
	if roleOrders(nil) != nil || roleAggregateOrders(nil) != nil || roleUserOrders(nil) != nil ||
		rolePresetOrders(nil) != nil || permissionOrders(nil) != nil {
		t.Error("an absent orderBy gave a non-nil order")
	}
}
