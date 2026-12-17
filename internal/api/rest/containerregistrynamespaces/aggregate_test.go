package containerregistrynamespacesrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

func TestAggregateGroupsTakeIsGlobalBetweenRegistryAndState(t *testing.T) {
	got, err := aggregateGroups(&gen.ContainerRegistryNamespaceGroupBy{
		State: &gen.EnumGroup{}, IsGlobal: &gen.BooleanGroup{}, RegistryId: &gen.UUIDGroup{},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []registrynamespace.GroupField{registrynamespace.GroupRegistryID, registrynamespace.GroupIsGlobal, registrynamespace.GroupState}
	if len(got) != len(want) {
		t.Fatalf("groups = %+v", got)
	}
	for i, g := range got {
		if g.Field != want[i] {
			t.Errorf("group %d = %v, want %v", i, g.Field, want[i])
		}
	}
}

func TestAggregateOrdersTakeIsGlobal(t *testing.T) {
	desc := gen.OrderDirection("desc")
	got, err := aggregateOrders([]gen.ContainerRegistryNamespaceAggregateOrderBy{{IsGlobal: &desc}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Field != registrynamespace.PartIsGlobal {
		t.Errorf("orders = %+v", got)
	}
}
