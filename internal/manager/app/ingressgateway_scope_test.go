package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// ingressGatewayScope is the server of the scope test.
type ingressGatewayScope struct {
	t    *testing.T
	base string
}

func (s ingressGatewayScope) post(token, path string, in map[string]any) reply {
	b, err := json.Marshal(in)
	require.NoError(s.t, err)
	return as(s.t, token).do(http.MethodPost, s.base+path, string(b))
}

// names is the Gateway names of the page of a search, and its total count checked against them.
func (s ingressGatewayScope) names(token, path string, in map[string]any) []string {
	s.t.Helper()
	r := s.post(token, path, in)
	wantStatus(s.t, path, r, http.StatusOK)
	out := []string{}
	for _, v := range r.body["items"].([]any) {
		out = append(out, v.(map[string]any)["gateway"].(map[string]any)["name"].(string))
	}
	require.EqualValues(s.t, len(out), r.body["total_count"], path)
	return out
}

// gql is the Gateway names of the list field of a parent.
func (s ingressGatewayScope) gql(token, parent, id, field string) []string {
	s.t.Helper()
	query := `query($id: UUID!) { ` + parent + `(id: $id) { ` + field + `(orderBy: [{createdAt: ASC}]) { items { gateway { name } } totalCount } } }`
	r := s.post(token, "/admin/gql", map[string]any{"query": query, "variables": map[string]any{"id": id}})
	wantStatus(s.t, query, r, http.StatusOK)
	require.Nil(s.t, r.body["errors"], "%v", r.body)
	page := r.body["data"].(map[string]any)[parent].(map[string]any)[field].(map[string]any)
	out := []string{}
	for _, v := range page["items"].([]any) {
		out = append(out, v.(map[string]any)["gateway"].(map[string]any)["name"].(string))
	}
	require.EqualValues(s.t, len(out), page["totalCount"])
	return out
}

// resourceGroup writes a resource group of the cluster, assigned to the domain and, with one
// given, to the project.
func ingressGatewayResourceGroup(t *testing.T, pool *pgxpool.Pool, name string, cluster any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id)
		INSERT INTO resource_groups (name, execution_environment_id, scheduling_profile_id) SELECT $1, $2, p.id FROM p RETURNING id`,
		name, cluster).Scan(&id))
	return id
}

// A domain and a project read the ingress gateways of the groups allowed to them, and no longer
// after the unlink.
func TestServerReadsIngressGatewaysOfTheAllowedGroups(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	domainAdmin := seed.NewUser(t, pool, seed.User{Domain: domain})
	outsider := seed.NewUser(t, pool, seed.User{Domain: domain})
	// The UPDATE shows that the link caps a role to the READ.
	grants := []seed.Grant{
		{On: ingressgateway.Type(), Perm: rbac.PermissionRead},
		{On: ingressgateway.Type(), Perm: rbac.PermissionUpdate},
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.DomainKind{}.Type(), Perm: rbac.PermissionRead},
	}
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: grants})
	seed.NewRole(t, pool, seed.Role{Scope: domain.Runtime(), Users: []entity.UserID{domainAdmin}, Grants: grants})
	s := ingressGatewayScope{t: t, base: startedServerAs(t, pool, scopeTokens{admin: admin, member: member, domain: domainAdmin, outsider: outsider}) + app.APIPrefix}

	first, second := ingressGatewayCluster(t, pool, "scope-first"), ingressGatewayCluster(t, pool, "scope-second")
	groups := map[string]string{}
	ids := map[string]string{}
	link := func(verb, kind, group string) {
		t.Helper()
		id := domain.UUID().String()
		if kind == "project" {
			id = project.UUID().String()
		}
		wantStatus(t, verb+" "+kind+" "+group, s.post("admin", "/v2/"+kind+"-ingress-gateway-groups/"+verb,
			map[string]any{kind + "_id": id, "ingress_gateway_group_id": groups[group]}), http.StatusOK)
	}
	create := func(name, group, cluster string) {
		t.Helper()
		r := s.post("admin", "/v2/ingress-gateways", map[string]any{
			"ingress_gateway_group_id": groups[group], "execution_environment_id": cluster, "kind": "kubernetes",
			"gateway": map[string]any{"namespace": "backend-ai", "name": name},
		})
		wantStatus(t, "create "+name, r, http.StatusCreated)
		ids[name] = r.body["id"].(string)
	}
	for _, group := range []string{"both", "of-domain", "of-project"} {
		r := s.post("admin", "/v2/ingress-gateway-groups", map[string]any{"name": group, "purpose": "public", "network": "external"})
		wantStatus(t, "group", r, http.StatusCreated)
		groups[group] = r.body["id"].(string)
	}
	link("link", "domain", "both")
	link("link", "project", "both")
	link("link", "domain", "of-domain")
	link("link", "project", "of-project")
	create("both-first", "both", first)
	create("both-second", "both", second)
	create("domain-first", "of-domain", first)
	create("project-first", "of-project", first)

	ofProject := "/v2/projects/" + project.UUID().String() + "/usable-ingress-gateways/search"
	ofDomain := "/v2/domains/" + domain.UUID().String() + "/allowed-ingress-gateways/search"
	ofGroup := func(group string) string {
		return "/v2/ingress-gateway-groups/" + groups[group] + "/ingress-gateways/search"
	}
	asc := map[string]any{"order_by": []any{map[string]any{"created_at": "asc"}}}

	for _, token := range []string{"member", "domain", "admin"} {
		require.Equal(t, []string{"both-first", "both-second"}, s.names(token, ofProject, asc), token)
		require.Equal(t, []string{"both-first", "both-second"}, s.gql(token, "project", project.UUID().String(), "usableIngressGateways"), token)
	}
	for _, token := range []string{"domain", "admin"} {
		require.Equal(t, []string{"both-first", "both-second", "domain-first"}, s.names(token, ofDomain, asc), token)
		require.Equal(t, []string{"both-first", "both-second", "domain-first"}, s.gql(token, "domain", domain.UUID().String(), "allowedIngressGateways"), token)
	}
	require.Empty(t, s.names("member", ofDomain, asc))
	require.Empty(t, s.names("outsider", ofDomain, asc))
	require.Empty(t, s.names("outsider", ofProject, asc))
	require.Equal(t, []string{"both-first", "both-second"}, s.names("member", ofGroup("both"), asc))
	require.Empty(t, s.names("outsider", ofGroup("both"), asc))
	require.Empty(t, s.names("member", ofGroup("of-domain"), asc))

	// A resource group keeps the ingress gateways of its cluster.
	assigned := ingressGatewayResourceGroup(t, pool, "scope-assigned", second)
	clusterless := ingressGatewayResourceGroup(t, pool, "scope-clusterless", nil)
	unassigned := ingressGatewayResourceGroup(t, pool, "scope-unassigned", first)
	for _, rg := range []uuid.UUID{assigned, clusterless, unassigned} {
		_, err := pool.Exec(t.Context(), `INSERT INTO domain_resource_group_relations (domain_id, resource_group_id) VALUES ($1, $2)`, domain.UUID(), rg)
		require.NoError(t, err)
	}
	for _, rg := range []uuid.UUID{assigned, clusterless} {
		_, err := pool.Exec(t.Context(), `INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2)`, project.UUID(), rg)
		require.NoError(t, err)
	}
	for rg, want := range map[uuid.UUID][]string{assigned: {"both-second"}, clusterless: {}, unassigned: {}} {
		require.Equal(t, want, s.names("member", ofProject, map[string]any{"resource_group_id": rg}))
	}
	r := s.post("member", "/admin/gql", map[string]any{
		"query":     `query($id: UUID!, $rg: UUID) { project(id: $id) { usableIngressGateways(resourceGroupId: $rg) { items { gateway { name } } } } }`,
		"variables": map[string]any{"id": project.UUID(), "rg": assigned},
	})
	require.Nil(t, r.body["errors"], "%v", r.body)
	require.Contains(t, mustJSON(t, r.body), `"items":[{"gateway":{"name":"both-second"}}]`)

	// The get and the node follow the link of either side; the update is refused.
	get := func(token, name string) reply {
		return as(t, token).do(http.MethodGet, s.base+"/v2/ingress-gateways/"+ids[name], "")
	}
	node := func(token, name string) reply {
		return s.post(token, "/admin/gql", map[string]any{
			"query":     `query($id: ID!) { node(id: $id) { ... on IngressGateway { gateway { namespace name } settings } } }`,
			"variables": map[string]any{"id": compat.EncodeRelayID("IngressGateway", uuid.MustParse(ids[name]))},
		})
	}
	wantStatus(t, "get by a member", get("member", "both-first"), http.StatusOK)
	wantStatus(t, "get of a group of the project alone", get("member", "project-first"), http.StatusOK)
	wantStatus(t, "get of a group of the domain alone", get("member", "domain-first"), http.StatusForbidden)
	wantStatus(t, "get by a domain admin", get("domain", "domain-first"), http.StatusOK)
	wantStatus(t, "get by an outsider", get("outsider", "both-first"), http.StatusForbidden)
	require.Contains(t, mustJSON(t, node("member", "both-first").body), `"name":"both-first"`)
	require.Contains(t, mustJSON(t, node("outsider", "both-first").body), `"node":null`)
	for _, token := range []string{"member", "domain"} {
		r := as(t, token).do(http.MethodPatch, s.base+"/v2/ingress-gateways/"+ids["both-first"], `{"gateway":{"namespace":"backend-ai","name":"taken"}}`)
		wantStatus(t, "update by "+token, r, http.StatusForbidden)
	}

	// Without the link of the domain the list of the project is empty, and the member still gets
	// the ingress gateway by its id through the link of the project.
	link("unlink", "domain", "both")
	require.Empty(t, s.names("member", ofProject, asc))
	require.Equal(t, []string{"domain-first"}, s.names("domain", ofDomain, asc))
	wantStatus(t, "get after the unlink of the domain", get("member", "both-first"), http.StatusOK)
	wantStatus(t, "get by the domain admin, whose role does not reach a link of a project", get("domain", "both-first"), http.StatusForbidden)

	link("unlink", "project", "both")
	require.Empty(t, s.names("member", ofGroup("both"), asc))
	wantStatus(t, "get after both unlinks", get("member", "both-first"), http.StatusForbidden)
	wantStatus(t, "get by the domain admin after both unlinks", get("domain", "both-first"), http.StatusForbidden)
	require.Contains(t, mustJSON(t, node("member", "both-first").body), `"node":null`)
	wantStatus(t, "get by a superadmin", get("admin", "both-first"), http.StatusOK)

	// The graph holds the group, not the global scope.
	var scopes string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT string_agg(DISTINCT s.entity_type, ',' ORDER BY s.entity_type)
		FROM virtual_entities n JOIN entity_memberships m ON m.member_entity_id = n.id JOIN virtual_entities s ON s.id = m.virtual_entity_id
		WHERE n.entity_type = 'ingress_gateway'`).Scan(&scopes))
	require.Equal(t, "ingress_gateway,ingress_gateway_group", scopes)
}

// scopeTokens authenticates the four users of the scope test by their bearer token.
type scopeTokens struct {
	admin, member, domain, outsider entity.UserID
}

func (a scopeTokens) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	switch r.Header.Get("Authorization") {
	case "Bearer admin":
		return requestctx.ActorUser{ID: a.admin, Role: rbac.Superadmin}, nil
	case "Bearer member":
		return requestctx.ActorUser{ID: a.member, Role: rbac.User}, nil
	case "Bearer domain":
		return requestctx.ActorUser{ID: a.domain, Role: rbac.User}, nil
	case "Bearer outsider":
		return requestctx.ActorUser{ID: a.outsider, Role: rbac.User}, nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}
