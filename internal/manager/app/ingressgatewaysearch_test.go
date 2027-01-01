package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// searchParent is the ingress gateway group or the ingress gateway of a search.
type searchParent struct {
	path, root, id string
}

func groupParent(id string) searchParent {
	return searchParent{path: "ingress-gateway-groups", root: "ingressGatewayGroup", id: id}
}

func gatewayParent(id string) searchParent {
	return searchParent{path: "ingress-gateways", root: "ingressGateway", id: id}
}

// searchParentIngresses searches the ingresses of the parent over both APIs, REST first. The
// GraphQL parent is read only by a caller with its READ.
func (f *accessTokenFixture) searchParentIngresses(user string, parent searchParent, body string, variables map[string]any) [2]answer {
	f.t.Helper()
	rest := f.rest(user, http.MethodPost, parent.path+"/"+parent.id+"/ingresses/search", body)
	query := `query($id: UUID!, $filter: IngressFilter, $orderBy: [IngressOrderBy!], $limit: Int, $offset: Int) {
		` + parent.root + `(id: $id) { ingresses(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) { totalCount items { ` + ingressSearchFields + ` } } } }`
	if variables == nil {
		variables = map[string]any{}
	}
	variables["id"] = parent.id
	gql := f.gql(user, query, variables)
	if gql.data != nil {
		gql.data, _ = gql.data["ingresses"].(map[string]any)
	}
	return [2]answer{rest, gql}
}

// userWith creates a user with the READ of the types in the project of the fixture.
func (f *accessTokenFixture) userWith(name string, types ...entity.Type) {
	f.t.Helper()
	domain := entity.NewID[entity.DomainKind](f.rows.scan(`SELECT domain_id FROM users WHERE id = $1`, f.admin.UUID()))
	f.users[name] = seed.NewUser(f.t, f.rows.pool, seed.User{Domain: domain})
	f.auth[name] = requestctx.ActorUser{ID: f.users[name], Role: rbac.User}
	grants := []seed.Grant{}
	for _, typ := range types {
		grants = append(grants, seed.Grant{On: typ, Perm: rbac.PermissionRead})
	}
	if len(grants) > 0 {
		seed.NewRole(f.t, f.rows.pool, seed.Role{Scope: f.project.Runtime(), Users: []entity.UserID{f.users[name]}, Grants: grants})
	}
}

// targetInCluster moves the target of the ingress to a new resource group of the execution
// environment, or of none for nil.
func (f *accessTokenFixture) targetInCluster(ingressID, name string, cluster any) {
	f.t.Helper()
	group := ingressGatewayResourceGroup(f.t, f.rows.pool, name, cluster)
	for _, table := range []string{"deployments", "sessions"} {
		f.exec(`UPDATE `+table+` SET resource_group_id = $1 WHERE id = (SELECT entity_id FROM ingresses WHERE id = $2)`, group, ingressID)
	}
}

// movedAddress is a second frontend of an ingress. previous is the group of an address it moved
// from, or nil; open tells whether the frontend has a url, so that the previous one is open.
type movedAddress struct {
	group, subdomain string
	previous         any
	open             bool
}

// secondAddress gives the ingress the frontend.
func (f *accessTokenFixture) secondAddress(ingressID string, a movedAddress) {
	f.t.Helper()
	f.exec(`WITH x AS (INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state, url,
			previous_ingress_gateway_group_id, previous_subdomain, previous_port)
			VALUES ($1, $2, $3::text, 443, 'pending', CASE WHEN $5 THEN 'https://old.example.com' END, $4::uuid,
				CASE WHEN $4::uuid IS NOT NULL THEN $3::text || '-old' END, CASE WHEN $4::uuid IS NOT NULL THEN 443 END)
			RETURNING id, ingress_gateway_group_id, previous_ingress_gateway_group_id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			SELECT ingress_gateway_group_id, $3::text, id FROM x
			UNION ALL SELECT previous_ingress_gateway_group_id, $3::text || '-old', id FROM x WHERE previous_ingress_gateway_group_id IS NOT NULL)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
		SELECT ingress_gateway_group_id, 443, id FROM x
		UNION ALL SELECT previous_ingress_gateway_group_id, 443, id FROM x WHERE previous_ingress_gateway_group_id IS NOT NULL`,
		ingressID, a.group, a.subdomain, a.previous, a.open)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerSearchesIngressesOfAnIngressGatewayGroupAndGateway(t *testing.T) {
	f := newAccessTokenFixture(t)
	group := func(name string) string {
		r := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateway-groups",
			`{"name":"`+name+`","purpose":"public","network":"external","wildcard_domain":"`+name+`.example.com"}`)
		wantStatus(t, "group "+name, r, http.StatusCreated)
		return r.body["id"].(string)
	}
	web, open, empty := f.group.String(), group("open"), group("empty")
	first, second := ingressGatewayCluster(t, f.rows.pool, "search-first"), ingressGatewayCluster(t, f.rows.pool, "search-second")
	gateway := func(name, group, cluster string) string {
		r := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateways",
			`{"ingress_gateway_group_id":"`+group+`","execution_environment_id":"`+cluster+`","kind":"kubernetes","gateway":{"namespace":"backend-ai","name":"`+name+`"}}`)
		wantStatus(t, "gateway "+name, r, http.StatusCreated)
		return r.body["id"].(string)
	}
	webFirst, webSecond := gateway("web-first", web, first), gateway("web-second", web, second)
	openFirst := gateway("open-first", open, first)

	// The targets run in the first cluster, but for those of endingDeployment and endingSession,
	// in the second one, and of deleting, in a resource group with no execution environment.
	f.exec(`UPDATE resource_groups SET execution_environment_id = $1`, first)
	f.targetInCluster(f.endingDeployment, "rg-second-deployment", second)
	f.targetInCluster(f.endingSession, "rg-second-session", second)
	f.targetInCluster(f.deleting, "rg-none", nil)
	// The deployment has two addresses that match the group web: its own one, and the previous
	// one of its address in open.
	f.secondAddress(f.deployment, movedAddress{group: open, subdomain: "moved", previous: web, open: true})
	// A releasing address is still open. A previous address counts only while it is open.
	f.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE ingress_id = $1`, f.session)
	f.secondAddress(f.addressless, movedAddress{group: open, subdomain: "never", previous: web})
	// moved is in the group web by its previous address alone.
	moved := f.ownedBy("admin")
	f.secondAddress(moved, movedAddress{group: open, subdomain: "left", previous: web, open: true})

	inWeb := []string{f.deployment, f.session, f.hidden, f.deleting, f.endingDeployment, f.endingSession, moved}
	inOpen := []string{f.deployment, f.addressless, moved}
	own := []string{f.deployment, f.session, f.deleting, f.endingDeployment, f.endingSession, moved}
	atWebFirst := []string{f.deployment, f.session, f.hidden, moved}
	atWebSecond := []string{f.endingDeployment, f.endingSession}

	groupType, gatewayType, ingressType := ingressgatewaygroup.Kind{}.Type(), ingressgateway.Kind{}.Type(), ingress.Kind{}.Type()
	f.userWith("both", groupType, gatewayType, ingressType)
	f.userWith("groupOnly", groupType)
	f.userWith("gatewayOnly", gatewayType)
	f.userWith("ingressOnly", ingressType)
	f.userWith("nothing")

	search := func(user string, parent searchParent) [2]answer {
		return f.searchParentIngresses(user, parent, `{}`, nil)
	}
	for _, user := range []string{"admin", "monitor"} {
		f.foundIngresses(user+" of web", search(user, groupParent(web)), inWeb...)
		f.foundIngresses(user+" of open", search(user, groupParent(open)), inOpen...)
		f.foundIngresses(user+" of empty", search(user, groupParent(empty)))
		f.foundIngresses(user+" of web-first", search(user, gatewayParent(webFirst)), atWebFirst...)
		f.foundIngresses(user+" of web-second", search(user, gatewayParent(webSecond)), atWebSecond...)
		f.foundIngresses(user+" of open-first", search(user, gatewayParent(openFirst)), inOpen...)
	}
	// The ingresses of the other project are in neither the page nor the total.
	f.foundIngresses("both of web", search("both", groupParent(web)), own...)
	f.foundIngresses("both of web-first", search("both", gatewayParent(webFirst)), f.deployment, f.session, moved)
	f.foundIngresses("groupOnly of web", search("groupOnly", groupParent(web)))
	f.foundIngresses("gatewayOnly of web-first", search("gatewayOnly", gatewayParent(webFirst)))

	// Without the READ of the parent the search is forbidden, and a missing parent answers the
	// same. REST answers it for a parent GraphQL does not read.
	for user, parents := range map[string][]searchParent{
		"groupOnly":   {gatewayParent(webFirst)},
		"gatewayOnly": {groupParent(web)},
		"ingressOnly": {groupParent(web), gatewayParent(webFirst)},
		"nothing":     {groupParent(web), gatewayParent(webFirst)},
		"both":        {groupParent(uuid.Must(uuid.NewV7()).String()), gatewayParent(uuid.Must(uuid.NewV7()).String())},
	} {
		for _, parent := range parents {
			r := f.rest(user, http.MethodPost, parent.path+"/"+parent.id+"/ingresses/search", `{}`)
			require.Equal(t, http.StatusForbidden, r.status, "%s of %s: code %q", user, parent.path, r.code)
		}
	}
	for _, user := range []string{"admin", "monitor"} {
		for _, parent := range []searchParent{groupParent(uuid.Must(uuid.NewV7()).String()), gatewayParent(uuid.Must(uuid.NewV7()).String())} {
			r := f.rest(user, http.MethodPost, parent.path+"/"+parent.id+"/ingresses/search", `{}`)
			require.Empty(t, entityIDs(t, r), "%s of a missing %s", user, parent.path)
		}
	}

	// The filter, the order and the page of the other ingress searches apply.
	one := f.searchParentIngresses("both", groupParent(web),
		`{"filter":{"target_entity_type":{"equals":"deployment"}},"order_by":[{"created_at":"asc"}],"limit":1}`,
		map[string]any{"filter": map[string]any{"targetEntityType": map[string]any{"equals": "deployment"}}, "orderBy": []any{map[string]any{"createdAt": "ASC"}}, "limit": 1})
	require.Equal(t, []string{f.deployment}, entityIDs(t, one[0]))
	require.Equal(t, []string{f.deployment}, entityIDs(t, one[1]))
	require.EqualValues(t, 4, one[0].data["total_count"])
	require.EqualValues(t, 4, one[1].data["totalCount"])
}
