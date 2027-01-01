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
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func TestServerSearchesIngressGatewayGroups(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member},
		Grants: []seed.Grant{{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead}}})

	// The default public group is allowed to the project and its domain.
	var group uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id FROM ingress_gateway_groups WHERE name = 'default-public'`).Scan(&group))
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES ($1, 'domain', $2)`,
			group, domain.UUID()); err != nil {
			return err
		}
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGatewayGroupUse{group: group, project: project})
		return err
	}))
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix

	body := func(v any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	restSearch := func(token, path string, in map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+path, body(in))
	}
	gqlDo := func(token, query string) reply {
		r := as(t, token).do(http.MethodPost, base+"/admin/gql", body(map[string]any{"query": query, "variables": map[string]any{"id": project.UUID()}}))
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	restNames := func(r reply) []string {
		wantStatus(t, "search", r, http.StatusOK)
		var out []string
		for _, v := range r.body["items"].([]any) {
			out = append(out, v.(map[string]any)["name"].(string))
		}
		require.Len(t, out, int(r.body["total_count"].(float64)))
		return out
	}
	gqlNames := func(page any) []string {
		var out []string
		for _, v := range page.(map[string]any)["items"].([]any) {
			out = append(out, v.(map[string]any)["name"].(string))
		}
		require.Len(t, out, int(page.(map[string]any)["totalCount"].(float64)))
		return out
	}

	all := restSearch("admin", "/v2/ingress-gateway-groups/search", map[string]any{
		"filter":   map[string]any{"OR": []any{map[string]any{"purpose": map[string]any{"equals": "public"}, "is_default": true}}},
		"order_by": []any{map[string]any{"name": "asc"}},
	})
	require.Equal(t, []string{"default-public"}, restNames(all))
	r := gqlDo("admin", `query { adminIngressGatewayGroups(filter: {OR: [{purpose: {equals: PUBLIC}, isDefault: true}]}, orderBy: [{name: ASC}]) { items { name } totalCount } }`)
	require.Nil(t, r.body["errors"], "%v", r.body)
	require.Equal(t, []string{"default-public"}, gqlNames(r.body["data"].(map[string]any)["adminIngressGatewayGroups"]))

	usable := "/v2/projects/" + project.UUID().String() + "/usable-ingress-gateway-groups/search"
	require.Equal(t, []string{"default-public"}, restNames(restSearch("user", usable, map[string]any{})))
	// The member reads the project over GraphQL, and its usable groups are the same.
	r = gqlDo("user", `query($id: UUID!) { project(id: $id) { usableIngressGatewayGroups { items { name } totalCount } } }`)
	require.Nil(t, r.body["errors"], "%v", r.body)
	got := r.body["data"].(map[string]any)["project"].(map[string]any)["usableIngressGatewayGroups"]
	require.Equal(t, []string{"default-public"}, gqlNames(got))

	wantStatus(t, "search of all as a user", restSearch("user", "/v2/ingress-gateway-groups/search", map[string]any{}), http.StatusForbidden)
	r = gqlDo("user", `query { adminIngressGatewayGroups { totalCount } }`)
	require.NotNil(t, r.body["errors"], "%v", r.body)
}
