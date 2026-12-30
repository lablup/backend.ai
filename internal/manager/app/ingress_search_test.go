package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func TestServerSearchesIngresses(t *testing.T) {
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgroupid.Kind{}.Type(), Perm: rbac.PermissionRead},
	}})

	var public, authed uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id FROM ingress_groups WHERE name = 'default-public'`).Scan(&public))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id FROM ingress_groups WHERE name = 'default-authenticated'`).Scan(&authed))
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGroupUse{group: public, project: project})
		return err
	}))
	first, second := ingressCluster(t, pool, "search-first"), ingressCluster(t, pool, "search-second")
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
		wantStatus(t, "create "+name, post("admin", "/v2/ingresses", map[string]any{
			"ingress_group_id": in.group, "execution_environment_id": in.cluster, "kind": "kubernetes",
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
			name: "all", rest: "/v2/ingresses/search",
			filter: map[string]any{"NOT": []any{map[string]any{"gateway_name": map[string]any{"equals": "b"}}}},
			query:  `query { adminIngresses(filter: {NOT: [{gatewayName: {equals: "b"}}]}, orderBy: [{createdAt: ASC}]) ` + fields + ` }`,
			path:   []string{"adminIngresses"}, want: []string{"a:", "c:pending"}, rawStates: []string{"a:", "c:PENDING"},
		},
		{
			name: "of a group", rest: "/v2/ingress-groups/" + public.String() + "/ingresses/search",
			query: `query($id: UUID!) { ingressGroup(id: $id) { ingresses(orderBy: [{createdAt: ASC}]) ` + fields + ` } }`,
			id:    public.String(), path: []string{"ingressGroup", "ingresses"}, want: []string{"a:", "b:"}, rawStates: []string{"a:", "b:"},
		},
		{
			name: "of an execution environment", rest: "/v2/execution-environments/" + first + "/ingresses/search",
			query: `query($id: UUID!) { executionEnvironment(id: $id) { ingresses(orderBy: [{createdAt: ASC}]) ` + fields + ` } }`,
			id:    first, path: []string{"executionEnvironment", "ingresses"}, want: []string{"a:", "c:pending"}, rawStates: []string{"a:", "c:PENDING"},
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

		wantStatus(t, tt.name+" as a user", post("user", tt.rest, map[string]any{}), http.StatusForbidden)
	}

	for _, query := range []string{
		`query { adminIngresses { totalCount } }`,
		// The member reads the group, not its ingresses.
		`query($id: UUID!) { ingressGroup(id: $id) { ingresses { totalCount } } }`,
	} {
		r := gqlDo("user", query, public.String())
		require.Contains(t, body(r.body["errors"]), "forbidden", "%v", r.body)
	}
}
