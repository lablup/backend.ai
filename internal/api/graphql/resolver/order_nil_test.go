package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

// A search without orderBy passes a nil order, which the store reads as the default order. An
// empty list would be refused.
func TestNoOrderByGivesTheDefaultOrder(t *testing.T) {
	if roleOrders(nil) != nil || roleAggregateOrders(nil) != nil || roleUserOrders(nil) != nil ||
		rolePresetOrders(nil) != nil || permissionOrders(nil) != nil {
		t.Error("an absent orderBy gave a non-nil order")
	}
}

// An empty orderBy that is not absent stays an empty list, which the store refuses as an order
// that names nothing.
func TestAnEmptyOrderByIsNotTheDefaultOrder(t *testing.T) {
	if roleOrders([]*gen.RoleOrderBy{}) == nil || roleAggregateOrders([]*gen.RoleAggregateOrderBy{}) == nil ||
		roleUserOrders([]*gen.RoleUserOrderBy{}) == nil || rolePresetOrders([]*gen.RolePresetOrderBy{}) == nil ||
		permissionOrders([]*gen.PermissionOrderBy{}) == nil {
		t.Error("an empty orderBy gave nil, which the store reads as the default order")
	}
}
