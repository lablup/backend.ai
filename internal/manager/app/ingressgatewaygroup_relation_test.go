package app_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// The link and unlink of a domain and a project answer the same over GraphQL and REST, and the
// groups a project may use follow them.
func TestServerServesIngressGatewayGroupRelations(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	grants := []seed.Grant{
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead},
	}
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: grants})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix

	post := func(token, path string, body map[string]any) reply {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		return as(t, token).do(http.MethodPost, base+path, string(b))
	}
	gqlDo := func(token, query string, input map[string]any) reply {
		r := post(token, "/admin/gql", map[string]any{"query": query, "variables": map[string]any{"input": input}})
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	code := func(r reply) any {
		t.Helper()
		errs, ok := r.body["errors"].([]any)
		require.True(t, ok, "%v", r.body)
		return errs[0].(map[string]any)["extensions"].(map[string]any)["code"]
	}
	created := post("admin", "/v2/ingress-gateway-groups", map[string]any{"name": "web", "purpose": "public", "network": "external"})
	wantStatus(t, "create", created, http.StatusCreated)
	group := created.body["id"].(string)
	usable := func() any {
		t.Helper()
		r := post("user", "/v2/projects/"+project.UUID().String()+"/usable-ingress-gateway-groups/search", map[string]any{})
		wantStatus(t, "usable", r, http.StatusOK)
		return r.body["total_count"]
	}

	ends := []struct {
		kind, field, gqlName, id string
	}{
		{"domain", "domain_id", "Domain", domain.UUID().String()},
		{"project", "project_id", "Project", project.UUID().String()},
	}
	mutation := func(verb, name, idField string) string {
		return `mutation($input: ` + name + `IngressGatewayGroupPairInput!) { ` + verb + name + `IngressGatewayGroup(input: $input) { ` + idField + ` ingressGatewayGroupId } }`
	}
	// Twice each: a link again succeeds.
	for _, end := range ends {
		idField := end.kind + "Id"
		body := map[string]any{end.field: end.id, "ingress_gateway_group_id": group}
		path := "/v2/" + end.kind + "-ingress-gateway-groups/"
		input := map[string]any{idField: end.id, "ingressGatewayGroupId": group}

		wantStatus(t, "REST link by a user", post("user", path+"link", body), http.StatusForbidden)
		require.Equal(t, "ingress-gateway-group_create_forbidden", code(gqlDo("user", mutation("link", end.gqlName, idField), input)))
		for range 2 {
			r := post("admin", path+"link", body)
			wantStatus(t, "REST link", r, http.StatusOK)
			require.Equal(t, body, r.body)
			g := gqlDo("admin", mutation("link", end.gqlName, idField), input)
			require.Nil(t, g.body["errors"], "%v", g.body)
			require.Equal(t, input, g.body["data"].(map[string]any)["link"+end.gqlName+"IngressGatewayGroup"])
		}
	}
	require.EqualValues(t, 1, usable())

	for _, end := range ends {
		idField := end.kind + "Id"
		body := map[string]any{end.field: end.id, "ingress_gateway_group_id": group}
		path := "/v2/" + end.kind + "-ingress-gateway-groups/"
		input := map[string]any{idField: end.id, "ingressGatewayGroupId": group}

		wantStatus(t, "REST unlink by a user", post("user", path+"unlink", body), http.StatusForbidden)
		require.Equal(t, "ingress-gateway-group_purge_forbidden", code(gqlDo("user", mutation("unlink", end.gqlName, idField), input)))
		r := post("admin", path+"unlink", body)
		wantStatus(t, "REST unlink", r, http.StatusOK)
		require.Equal(t, body, r.body)
		require.EqualValues(t, 0, usable())
		wantStatus(t, "REST unlink again", post("admin", path+"unlink", body), http.StatusNotFound)
		require.Equal(t, "ingress-gateway-group_purge_not-found", code(gqlDo("admin", mutation("unlink", end.gqlName, idField), input)))

		g := gqlDo("admin", mutation("link", end.gqlName, idField), input)
		require.Nil(t, g.body["errors"], "%v", g.body)
		g = gqlDo("admin", mutation("unlink", end.gqlName, idField), input)
		require.Nil(t, g.body["errors"], "%v", g.body)
		require.Equal(t, input, g.body["data"].(map[string]any)["unlink"+end.gqlName+"IngressGatewayGroup"])
		wantStatus(t, "REST link back", post("admin", path+"link", body), http.StatusOK)
		require.EqualValues(t, 1, usable())
	}
}

// The allowed groups of a domain and a project are those linked to each, the same over GraphQL
// and REST. A user with no permission gets no id and no count.
func TestServerServesAllowedIngressGatewayGroups(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	outsider := seed.NewUser(t, pool, seed.User{Domain: domain})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: outsider}) + app.APIPrefix

	post := func(token, path string, body map[string]any) reply {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		return as(t, token).do(http.MethodPost, base+path, string(b))
	}
	// One group is linked to the domain alone and one to the project alone.
	ends := []struct {
		kind, id, group, groupID string
	}{
		{"domain", domain.UUID().String(), "of-domain", ""},
		{"project", project.UUID().String(), "of-project", ""},
	}
	for i, end := range ends {
		created := post("admin", "/v2/ingress-gateway-groups", map[string]any{"name": end.group, "purpose": "public", "network": "external"})
		wantStatus(t, "create", created, http.StatusCreated)
		ends[i].groupID = created.body["id"].(string)
		wantStatus(t, "link", post("admin", "/v2/"+end.kind+"-ingress-gateway-groups/link",
			map[string]any{end.kind + "_id": end.id, "ingress_gateway_group_id": ends[i].groupID}), http.StatusOK)
	}

	restIDs := func(token, path string) []string {
		r := post(token, path, map[string]any{})
		wantStatus(t, path, r, http.StatusOK)
		out := []string{}
		for _, v := range r.body["items"].([]any) {
			out = append(out, v.(map[string]any)["id"].(string))
		}
		require.EqualValues(t, len(out), r.body["total_count"])
		return out
	}
	gqlIDs := func(token, kind, id, field string) []string {
		query := `query($id: UUID!) { ` + kind + `(id: $id) { ` + field + ` { items { entityId } totalCount } } }`
		r := post(token, "/admin/gql", map[string]any{"query": query, "variables": map[string]any{"id": id}})
		wantStatus(t, query, r, http.StatusOK)
		require.Nil(t, r.body["errors"], "%v", r.body)
		page := r.body["data"].(map[string]any)[kind].(map[string]any)[field].(map[string]any)
		out := []string{}
		for _, v := range page["items"].([]any) {
			out = append(out, v.(map[string]any)["entityId"].(string))
		}
		require.EqualValues(t, len(out), page["totalCount"])
		return out
	}
	rest := func(kind, id string) string {
		return "/v2/" + kind + "s/" + id + "/allowed-ingress-gateway-groups/search"
	}

	for _, end := range ends {
		require.Equal(t, []string{end.groupID}, restIDs("admin", rest(end.kind, end.id)))
		require.Equal(t, []string{end.groupID}, gqlIDs("admin", end.kind, end.id, "allowedIngressGatewayGroups"))
		require.Empty(t, restIDs("user", rest(end.kind, end.id)))
	}
	require.Empty(t, gqlIDs("admin", "project", project.UUID().String(), "usableIngressGatewayGroups"))

	for _, end := range ends {
		wantStatus(t, "unlink", post("admin", "/v2/"+end.kind+"-ingress-gateway-groups/unlink",
			map[string]any{end.kind + "_id": end.id, "ingress_gateway_group_id": end.groupID}), http.StatusOK)
		require.Empty(t, restIDs("admin", rest(end.kind, end.id)))
		require.Empty(t, gqlIDs("admin", end.kind, end.id, "allowedIngressGatewayGroups"))
	}
}

// The domains and projects of a group are the same over GraphQL and REST. A user with no
// global permission gets no id and no count.
func TestServerServesIngressGatewayGroupHolders(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	other := seed.NewDomain(t, pool, seed.Domain{})
	projects := []entity.ProjectID{
		seed.NewProject(t, pool, seed.Project{Domain: domain}),
		seed.NewProject(t, pool, seed.Project{Domain: other}),
	}
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: domain.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.DomainKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix

	post := func(token, path string, body map[string]any) reply {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		return as(t, token).do(http.MethodPost, base+path, string(b))
	}
	created := post("admin", "/v2/ingress-gateway-groups", map[string]any{"name": "web", "purpose": "public", "network": "external"})
	wantStatus(t, "create", created, http.StatusCreated)
	group := created.body["id"].(string)

	ends := []struct {
		kind, gqlName string
		ids           []string
	}{
		{"domain", "Domain", []string{domain.UUID().String(), other.UUID().String()}},
		{"project", "Project", []string{projects[0].UUID().String(), projects[1].UUID().String()}},
	}
	for _, end := range ends {
		slices.Sort(end.ids)
		for _, id := range end.ids {
			wantStatus(t, "link", post("admin", "/v2/"+end.kind+"-ingress-gateway-groups/link",
				map[string]any{end.kind + "_id": id, "ingress_gateway_group_id": group}), http.StatusOK)
		}
	}

	rest := func(token, kind string, body map[string]any) ([]string, any) {
		path := "/v2/ingress-gateway-groups/" + group + "/" + kind + "s/search"
		r := post(token, path, body)
		wantStatus(t, path, r, http.StatusOK)
		out := []string{}
		for _, v := range r.body["items"].([]any) {
			require.Equal(t, group, v.(map[string]any)["ingress_gateway_group_id"])
			out = append(out, v.(map[string]any)[kind+"_id"].(string))
		}
		return out, r.body["total_count"]
	}
	gql := func(token, kind, gqlName, args string, variables map[string]any) ([]string, any) {
		field, idField := kind+"s", kind+"Id"
		query := `query($id: UUID!, $filter: ` + gqlName + `IngressGatewayGroupFilter) { ingressGatewayGroup(id: $id) { ` + field +
			`(filter: $filter` + args + `) { items { ` + idField + ` ingressGatewayGroupId } totalCount } } }`
		variables["id"] = group
		r := post(token, "/admin/gql", map[string]any{"query": query, "variables": variables})
		wantStatus(t, query, r, http.StatusOK)
		require.Nil(t, r.body["errors"], "%v", r.body)
		page := r.body["data"].(map[string]any)["ingressGatewayGroup"].(map[string]any)[field].(map[string]any)
		out := []string{}
		for _, v := range page["items"].([]any) {
			require.Equal(t, group, v.(map[string]any)["ingressGatewayGroupId"])
			out = append(out, v.(map[string]any)[idField].(string))
		}
		return out, page["totalCount"]
	}

	for _, end := range ends {
		ids, total := rest("admin", end.kind, map[string]any{})
		require.Equal(t, end.ids, ids)
		require.EqualValues(t, 2, total)
		ids, total = gql("admin", end.kind, end.gqlName, "", map[string]any{})
		require.Equal(t, end.ids, ids)
		require.EqualValues(t, 2, total)

		ids, total = rest("admin", end.kind, map[string]any{"limit": 1, "offset": 1})
		require.Equal(t, end.ids[1:], ids)
		require.EqualValues(t, 2, total)
		ids, total = gql("admin", end.kind, end.gqlName, ", limit: 1, offset: 1", map[string]any{})
		require.Equal(t, end.ids[1:], ids)
		require.EqualValues(t, 2, total)

		ids, total = rest("admin", end.kind, map[string]any{"filter": map[string]any{end.kind + "_id": map[string]any{"equals": end.ids[0]}}})
		require.Equal(t, end.ids[:1], ids)
		require.EqualValues(t, 1, total)
		ids, total = gql("admin", end.kind, end.gqlName, "", map[string]any{"filter": map[string]any{end.kind + "Id": map[string]any{"equals": end.ids[0]}}})
		require.Equal(t, end.ids[:1], ids)
		require.EqualValues(t, 1, total)

		ids, total = rest("user", end.kind, map[string]any{})
		require.Empty(t, ids)
		require.EqualValues(t, 0, total)
		ids, total = gql("user", end.kind, end.gqlName, "", map[string]any{})
		require.Empty(t, ids)
		require.EqualValues(t, 0, total)
	}

	for _, end := range ends {
		wantStatus(t, "unlink", post("admin", "/v2/"+end.kind+"-ingress-gateway-groups/unlink",
			map[string]any{end.kind + "_id": end.ids[0], "ingress_gateway_group_id": group}), http.StatusOK)
		ids, total := rest("admin", end.kind, map[string]any{})
		require.Equal(t, end.ids[1:], ids)
		require.EqualValues(t, 1, total)
		ids, total = gql("admin", end.kind, end.gqlName, "", map[string]any{})
		require.Equal(t, end.ids[1:], ids)
		require.EqualValues(t, 1, total)
	}
}
