package ingressgatewaystore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

func gatewayNames(res query.Result[ingressgateway.IngressGateway]) []string {
	out := make([]string, len(res.Items))
	for i, v := range res.Items {
		out[i] = v.Gateway.Name
	}
	return out
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	first, second := e.cluster(t, "first", "backend-ai"), e.cluster(t, "second", "backend-ai")
	public := e.group(t, "public")
	authed := entity.NewID[ingressgatewaygroupid.Kind](e.id(t,
		`INSERT INTO ingress_gateway_groups (name, purpose, network) VALUES ('authed', 'authenticated', 'external') RETURNING id`))

	create := func(to target, name string) ingressgateway.IngressGateway {
		v, err := e.store.Create(e.admin, input(to, name))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	create(target{public, first}, "a")
	create(target{public, second}, "b")
	applied := create(target{authed, first}, "c")
	create(target{authed, second}, "d")
	e.saveAuth(t, applied, "c", ingressgateway.AuthStatus{State: ingressgateway.AuthApplied})

	oldest := []query.Order[ingressgateway.OrderField]{{Field: ingressgateway.OrderCreatedAt, Direction: query.Asc}}
	check := func(step string, res query.Result[ingressgateway.IngressGateway], err error, total int, want ...string) {
		t.Helper()
		if err != nil || !slices.Equal(gatewayNames(res), want) || res.Total != total {
			t.Errorf("%s = %v, %d, %v; want %v of %d", step, gatewayNames(res), res.Total, err, want, total)
		}
	}

	res, err := e.store.GlobalSearch(e.admin, ingressgateway.SearchInput{})
	check("the default order", res, err, 4, "d", "c", "b", "a")
	for _, v := range res.Items {
		var want *ingressgateway.AuthState
		switch v.Gateway.Name {
		case "c":
			want = new(ingressgateway.AuthApplied)
		case "d":
			want = new(ingressgateway.AuthPending)
		}
		if (v.Auth == nil) != (want == nil) || (want != nil && v.Auth.State != *want) {
			t.Errorf("auth of %s = %+v", v.Gateway.Name, v.Auth)
		}
	}

	res, err = e.store.GlobalSearch(e.admin, ingressgateway.SearchInput{Order: oldest, Page: query.Page{Limit: new(2), Offset: new(1)}})
	check("a page", res, err, 4, "b", "c")
	res, err = e.store.GlobalSearch(e.admin, ingressgateway.SearchInput{Filter: ingressgateway.Filter{Or: []ingressgateway.Filter{
		{GatewayName: &query.StringFilter{Equals: new("a")}},
		{IngressGatewayGroupID: &query.UUIDFilter{Equals: new(authed.UUID())}, ExecutionEnvironmentID: &query.UUIDFilter{Equals: new(second.UUID())}},
	}}, Order: oldest})
	check("the filter", res, err, 2, "a", "d")

	res, err = e.store.SearchOfGroup(e.admin, authed, ingressgateway.SearchInput{Order: oldest})
	check("of a group", res, err, 2, "c", "d")
	if len(res.Items) == 2 && (res.Items[0].Auth == nil || res.Items[0].Auth.State != ingressgateway.AuthApplied) {
		t.Errorf("auth of a group search = %+v", res.Items[0].Auth)
	}
	res, err = e.store.SearchOfExecutionEnvironment(e.admin, second, ingressgateway.SearchInput{Order: oldest, Page: query.Page{Limit: new(1)}})
	check("of an execution environment", res, err, 2, "b")
	// The filter does not widen the search to another parent.
	res, err = e.store.SearchOfGroup(e.admin, public, ingressgateway.SearchInput{Filter: ingressgateway.Filter{Or: []ingressgateway.Filter{
		{IngressGatewayGroupID: &query.UUIDFilter{Equals: new(authed.UUID())}},
		{GatewayName: &query.StringFilter{Equals: new("b")}},
	}}})
	check("of a group with a filter of another", res, err, 1, "b")
	res, err = e.store.SearchOfGroup(e.admin, ingressgatewaygroupid.IngressGatewayGroupID{}, ingressgateway.SearchInput{})
	check("of no group", res, err, 0)

	monitor := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: seed.NewDomain(t, e.pool, seed.Domain{})}), rbac.Monitor)
	res, err = e.store.SearchOfGroup(monitor, public, ingressgateway.SearchInput{Order: oldest})
	check("as a monitor", res, err, 2, "a", "b")

	// A role that reads ingress gateway groups and execution environments does not search ingress gateways.
	domain := seed.NewDomain(t, e.pool, seed.Domain{})
	member := seed.NewUser(t, e.pool, seed.User{Domain: domain})
	seed.NewRole(t, e.pool, seed.Role{Scope: domain.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.ExecutionEnvironmentKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgatewaygroupid.Kind{}.Type(), Perm: rbac.PermissionRead},
	}})
	user := userCtx(member, rbac.User)
	_, err = e.store.GlobalSearch(user, ingressgateway.SearchInput{})
	_, ofGroup := e.store.SearchOfGroup(user, public, ingressgateway.SearchInput{})
	_, ofEnvironment := e.store.SearchOfExecutionEnvironment(user, first, ingressgateway.SearchInput{})
	for step, err := range map[string]error{"all": err, "of a group": ofGroup, "of an environment": ofEnvironment} {
		if !errors.Is(err, errcode.Forbidden) {
			t.Errorf("search %s as a user = %v, want Forbidden", step, err)
		}
	}
	res, err = e.store.ListUnderGroup(user, public, ingressgateway.SearchInput{})
	check("the list under a group as a user", res, err, 0)
	res, err = e.store.ListUnderExecutionEnvironment(user, first, ingressgateway.SearchInput{})
	check("the list under an environment as a user", res, err, 0)
	res, err = e.store.ListUnderExecutionEnvironment(e.admin, first, ingressgateway.SearchInput{Order: oldest})
	check("the list under an environment as a superadmin", res, err, 2, "a", "c")

	reader := seed.NewUser(t, e.pool, seed.User{Domain: domain})
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	seed.NewRole(t, e.pool, seed.Role{Scope: singletons.Global, Users: []entity.UserID{reader}, Grants: []seed.Grant{
		{On: ingressgateway.Type(), Perm: rbac.PermissionRead},
	}})
	res, err = e.store.ListUnderGroup(userCtx(reader, rbac.User), public, ingressgateway.SearchInput{Order: oldest})
	check("the list under a group with the global read", res, err, 2, "a", "b")
}
