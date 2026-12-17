package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

func TestContainerRegistryNamespaceGroupsTakeIsGlobalBetweenRegistryAndState(t *testing.T) {
	got, err := containerRegistryNamespaceGroups(&gen.ContainerRegistryNamespaceGroupBy{
		State: &gen.EnumGroup{}, IsGlobal: &gen.BooleanGroup{}, RegistryID: &gen.UUIDGroup{},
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

func TestContainerRegistryNamespaceAggregateOrdersTakeIsGlobal(t *testing.T) {
	desc := gen.OrderDirectionDesc
	got, err := containerRegistryNamespaceAggregateOrders([]*gen.ContainerRegistryNamespaceAggregateOrderBy{{IsGlobal: &desc}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Field != registrynamespace.PartIsGlobal {
		t.Errorf("orders = %+v", got)
	}
}

func TestDeploymentStrategyGroupAcceptsIncludeNull(t *testing.T) {
	for _, v := range []bool{true, false} {
		got, err := deploymentGroups(&gen.DeploymentGroupBy{Strategy: &gen.StringGroup{IncludeNull: &v}})
		if err != nil || len(got) != 1 {
			t.Errorf("includeNull %v: %+v, %v", v, got, err)
		}
	}
}
