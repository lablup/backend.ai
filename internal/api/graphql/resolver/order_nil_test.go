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

// An omitted orderBy gives a nil order in every search, aggregate and nested list, and an empty
// one stays an empty list.
func TestEveryOrdersFunctionReadsAnOmittedOrderByAsNil(t *testing.T) {
	if entityLabelOrders(nil) != nil || fairShareOrders(nil) != nil || fairShareOrders(domainOrderKeys(nil)) != nil ||
		fairShareOrders(projectOrderKeys(nil)) != nil || fairShareOrders(userOrderKeys(nil)) != nil || projectOrders(nil) != nil ||
		userOrders(nil) != nil || deploymentOrders(nil) != nil || artifactOrders(nil) != nil ||
		artifactRegistryOrders(nil) != nil || containerRegistryOrders(nil) != nil ||
		containerRegistryNamespaceOrders(nil) != nil || credentialOrders(nil) != nil ||
		schedulingProfileOrders(nil) != nil || sessionProfileOrders(nil) != nil ||
		sessionTemplateOrders(nil) != nil {
		t.Error("an absent orderBy gave a non-nil order")
	}
	if entityLabelOrders([]*gen.EntityLabelOrderBy{}) == nil || userOrders([]*gen.UserOrderBy{}) == nil ||
		fairShareOrders([]orderKey{}) == nil {
		t.Error("an empty orderBy gave nil")
	}
	if o, err := containerRegistryNamespaceAggregateOrders(nil); o != nil || err != nil {
		t.Errorf("containerRegistryNamespaceAggregateOrders(nil) = %v, %v", o, err)
	}
	if deploymentAggregateOrders(nil) != nil || artifactAggregateOrders(nil) != nil ||
		containerRegistryAggregateOrders(nil) != nil || schedulingProfileAggregateOrders(nil) != nil {
		t.Error("an absent aggregate orderBy gave a non-nil order")
	}
}
