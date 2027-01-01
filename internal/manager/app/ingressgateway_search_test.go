package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func TestServerSearchesIngressGateways(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgatewaygroupid.Kind{}.Type(), Perm: rbac.PermissionRead},
		// A role of a project reads the ingress gateways of a group the project uses.
		{On: ingressgateway.Type(), Perm: rbac.PermissionRead},
	}})
	first, second := ingressGatewayCluster(t, pool, "search-first"), ingressGatewayCluster(t, pool, "search-second")
	// The member reads execution environments, not the ingress gateways of the global scope.
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	seed.NewRole(t, pool, seed.Role{Scope: singletons.Global, Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.ExecutionEnvironmentKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	// The environment is written by SQL, so it has no node the role reaches until this.
	environment := entity.NewID[entity.ExecutionEnvironmentKind](uuid.MustParse(first))
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, environment.Runtime(), []entity.RuntimeID{singletons.Global})
	}))

	var public, authed uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id FROM ingress_gateway_groups WHERE name = 'default-public'`).Scan(&public))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id FROM ingress_gateway_groups WHERE name = 'default-authenticated'`).Scan(&authed))
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES ($1, 'domain', $2)`,
			public, domain.UUID()); err != nil {
			return err
		}
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGatewayGroupUse{group: public, project: project})
		return err
	}))
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix

	body := func(v any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	post := func(token, path string, in map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+path, body(in))
	}
	for i, in := range []struct {
		group   uuid.UUID
		cluster string
	}{{public, first}, {public, second}, {authed, first}} {
		name := []string{"a", "b", "c"}[i]
		wantStatus(t, "create "+name, post("admin", "/v2/ingress-gateways", map[string]any{
			"ingress_gateway_group_id": in.group, "execution_environment_id": in.cluster, "kind": "kubernetes",
			"gateway": map[string]any{"namespace": "backend-ai", "name": name},
		}), http.StatusCreated)
	}

	// found is the Gateway names and the auth states of a page, and its total count.
	found := func(page any, total, state string) ([]string, int) {
		p := page.(map[string]any)
		var out []string
		for _, v := range p["items"].([]any) {
			item := v.(map[string]any)
			s, _ := item[state].(string)
			out = append(out, item["gateway"].(map[string]any)["name"].(string)+":"+s)
		}
		return out, int(p[total].(float64))
	}
	rest := func(path string, in map[string]any) ([]string, int) {
		r := post("admin", path, in)
		wantStatus(t, path, r, http.StatusOK)
		return found(r.body, "total_count", "auth_state")
	}
	gqlDo := func(token, query, id string) reply {
		r := as(t, token).do(http.MethodPost, base+"/admin/gql", body(map[string]any{"query": query, "variables": map[string]any{"id": id}}))
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	gql := func(query, id string, path ...string) ([]string, int) {
		r := gqlDo("admin", query, id)
		require.Nil(t, r.body["errors"], "%v", r.body)
		v := r.body["data"]
		for _, k := range path {
			v = v.(map[string]any)[k]
		}
		return found(v, "totalCount", "authState")
	}
	const fields = `{ items { gateway { name } authState } totalCount }`
	asc := []any{map[string]any{"created_at": "asc"}}

	for _, tt := range []struct {
		name, rest string
		filter     map[string]any
		query, id  string
		path       []string
		want       []string
		rawStates  []string
	}{
		{
			name: "all", rest: "/v2/ingress-gateways/search",
			filter: map[string]any{"NOT": []any{map[string]any{"gateway_name": map[string]any{"equals": "b"}}}},
			query:  `query { adminIngressGateways(filter: {NOT: [{gatewayName: {equals: "b"}}]}, orderBy: [{createdAt: ASC}]) ` + fields + ` }`,
			path:   []string{"adminIngressGateways"}, want: []string{"a:", "c:pending"}, rawStates: []string{"a:", "c:PENDING"},
		},
		{
			name: "of a group", rest: "/v2/ingress-gateway-groups/" + public.String() + "/ingress-gateways/search",
			query: `query($id: UUID!) { ingressGatewayGroup(id: $id) { ingressGateways(orderBy: [{createdAt: ASC}]) ` + fields + ` } }`,
			id:    public.String(), path: []string{"ingressGatewayGroup", "ingressGateways"}, want: []string{"a:", "b:"}, rawStates: []string{"a:", "b:"},
		},
		{
			name: "of an execution environment", rest: "/v2/execution-environments/" + first + "/ingress-gateways/search",
			query: `query($id: UUID!) { executionEnvironment(id: $id) { ingressGateways(orderBy: [{createdAt: ASC}]) ` + fields + ` } }`,
			id:    first, path: []string{"executionEnvironment", "ingressGateways"}, want: []string{"a:", "c:pending"}, rawStates: []string{"a:", "c:PENDING"},
		},
	} {
		in := map[string]any{"order_by": asc}
		if tt.filter != nil {
			in["filter"] = tt.filter
		}
		names, total := rest(tt.rest, in)
		require.Equal(t, tt.want, names, tt.name)
		require.Equal(t, len(tt.want), total, tt.name)
		names, total = gql(tt.query, tt.id, tt.path...)
		require.Equal(t, tt.rawStates, names, tt.name)
		require.Equal(t, len(tt.want), total, tt.name)

		// The member reads the ingress gateways of the group the project uses.
		status := http.StatusForbidden
		if tt.name == "of a group" {
			status = http.StatusOK
		}
		wantStatus(t, tt.name+" as a user", post("user", tt.rest, map[string]any{}), status)
	}

	r := gqlDo("user", `query { adminIngressGateways { totalCount } }`, "")
	require.Contains(t, body(r.body["errors"]), "forbidden", "%v", r.body)

	// Under a parent the member reads, the list is empty and the parent stays.
	const empty = `{"items":[],"totalCount":0}`
	r = gqlDo("user", `query($id: UUID!) { project(id: $id) { usableIngressGatewayGroups { items { name ingressGateways(orderBy: [{createdAt: ASC}]) { totalCount items { gateway { name } } } } totalCount } } }`, project.UUID().String())
	require.Nil(t, r.body["errors"], "%v", r.body)
	require.JSONEq(t, `{"project":{"usableIngressGatewayGroups":{"items":[{"name":"default-public","ingressGateways":{"totalCount":2,"items":[{"gateway":{"name":"a"}},{"gateway":{"name":"b"}}]}}],"totalCount":1}}}`, body(r.body["data"]))
	r = gqlDo("user", `query($id: UUID!) { executionEnvironment(id: $id) { ingressGateways { totalCount items { id } } } }`, first)
	require.Nil(t, r.body["errors"], "%v", r.body)
	require.JSONEq(t, `{"executionEnvironment":{"ingressGateways":`+empty+`}}`, body(r.body["data"]))
}
