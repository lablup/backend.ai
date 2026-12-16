package resolver

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestNetworkNodeUsesTheNamesOfTheEnums(t *testing.T) {
	n := network.Network{
		ID: entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7())), Name: "n", Driver: "bridge",
		ProjectID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())),
		State:     network.StateCreating, CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(2, 0),
	}
	got := networkNode(n)
	if got.State != gen.NetworkStateCreating || got.DesiredState != nil || got.EntityID != n.ID.UUID() || got.ProjectID != n.ProjectID.UUID() {
		t.Fatalf("node = %+v, want creating and no request", got)
	}
	n.DesiredState = network.DesiredPurged
	if d := networkNode(n).DesiredState; d == nil || *d != gen.NetworkDesiredStatePurged {
		t.Errorf("desired state = %v, want PURGED", d)
	}
}

func TestNetworkFilterTakesEveryCondition(t *testing.T) {
	name, driver := "a", "bridge"
	state := gen.NetworkStateReady
	got, err := networkAdminFilter(gen.AdminNetworkFilter{
		Name: &gen.StringFilter{StartsWith: &name}, Driver: &gen.StringFilter{Equals: &driver},
		State: &gen.NetworkStateEnumFilter{Equals: &state},
		Or:    []*gen.AdminNetworkFilter{{Name: &gen.StringFilter{Equals: &name}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name == nil || got.Driver == nil || got.State == nil || *got.State.Equals != network.StateReady || len(got.Or) != 1 || !got.HasState() {
		t.Fatalf("filter = %+v", got)
	}
}

func TestNetworkScopesTakeDomainsAndProjects(t *testing.T) {
	d, p := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	got, err := networkScopes(gen.NetworkScope{DomainIds: []uuid.UUID{d}, ProjectIds: []uuid.UUID{p}})
	if err != nil || len(got) != 2 || got[0].Kind != network.ScopeDomain || got[1].Kind != network.ScopeProject {
		t.Fatalf("scopes = %+v, %v", got, err)
	}
	if _, err := networkScopes(gen.NetworkScope{}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a scope with no id: %v, want invalid input", err)
	}
}

func TestNetworkOrdersKeepTheKeyOrder(t *testing.T) {
	asc, desc := gen.OrderDirectionAsc, gen.OrderDirectionDesc
	got := networkOrders([]*gen.NetworkOrderBy{{Name: &asc}, {UpdatedAt: &desc}})
	if len(got) != 2 || got[0].Field != network.OrderName || got[0].Direction != query.Asc || got[1].Field != network.OrderUpdatedAt || got[1].Direction != query.Desc {
		t.Fatalf("orders = %+v", got)
	}
}
