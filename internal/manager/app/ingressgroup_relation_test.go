package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// The link and unlink of a domain and a project answer the same over GraphQL and REST, and the
// groups a project may use follow them.
func TestServerServesIngressGroupRelations(t *testing.T) {
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	grants := []seed.Grant{
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgroup.Type(), Perm: rbac.PermissionRead},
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
	created := post("admin", "/v2/ingress-groups", map[string]any{"name": "web", "purpose": "public", "network": "external"})
	wantStatus(t, "create", created, http.StatusCreated)
	group := created.body["id"].(string)
	usable := func() any {
		t.Helper()
		r := post("user", "/v2/projects/"+project.UUID().String()+"/usable-ingress-groups/search", map[string]any{})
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
		return `mutation($input: ` + name + `IngressGroupPairInput!) { ` + verb + name + `IngressGroup(input: $input) { ` + idField + ` ingressGroupId } }`
	}
	// Twice each: a link again succeeds.
	for _, end := range ends {
		idField := end.kind + "Id"
		body := map[string]any{end.field: end.id, "ingress_group_id": group}
		path := "/v2/" + end.kind + "-ingress-groups/"
		input := map[string]any{idField: end.id, "ingressGroupId": group}

		wantStatus(t, "REST link by a user", post("user", path+"link", body), http.StatusForbidden)
		require.Equal(t, "ingress-group_create_forbidden", code(gqlDo("user", mutation("link", end.gqlName, idField), input)))
		for range 2 {
			r := post("admin", path+"link", body)
			wantStatus(t, "REST link", r, http.StatusOK)
			require.Equal(t, body, r.body)
			g := gqlDo("admin", mutation("link", end.gqlName, idField), input)
			require.Nil(t, g.body["errors"], "%v", g.body)
			require.Equal(t, input, g.body["data"].(map[string]any)["link"+end.gqlName+"IngressGroup"])
		}
	}
	require.EqualValues(t, 1, usable())

	for _, end := range ends {
		idField := end.kind + "Id"
		body := map[string]any{end.field: end.id, "ingress_group_id": group}
		path := "/v2/" + end.kind + "-ingress-groups/"
		input := map[string]any{idField: end.id, "ingressGroupId": group}

		wantStatus(t, "REST unlink by a user", post("user", path+"unlink", body), http.StatusForbidden)
		require.Equal(t, "ingress-group_purge_forbidden", code(gqlDo("user", mutation("unlink", end.gqlName, idField), input)))
		r := post("admin", path+"unlink", body)
		wantStatus(t, "REST unlink", r, http.StatusOK)
		require.Equal(t, body, r.body)
		require.EqualValues(t, 0, usable())
		wantStatus(t, "REST unlink again", post("admin", path+"unlink", body), http.StatusNotFound)
		require.Equal(t, "ingress-group_purge_not-found", code(gqlDo("admin", mutation("unlink", end.gqlName, idField), input)))

		g := gqlDo("admin", mutation("link", end.gqlName, idField), input)
		require.Nil(t, g.body["errors"], "%v", g.body)
		g = gqlDo("admin", mutation("unlink", end.gqlName, idField), input)
		require.Nil(t, g.body["errors"], "%v", g.body)
		require.Equal(t, input, g.body["data"].(map[string]any)["unlink"+end.gqlName+"IngressGroup"])
		wantStatus(t, "REST link back", post("admin", path+"link", body), http.StatusOK)
		require.EqualValues(t, 1, usable())
	}
}

// The allowed groups of a domain and a project are those linked to each, the same over GraphQL
// and REST. A user with no permission gets no id and no count.
func TestServerServesAllowedIngressGroups(t *testing.T) {
	pool := dbtest.New(t)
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
		created := post("admin", "/v2/ingress-groups", map[string]any{"name": end.group, "purpose": "public", "network": "external"})
		wantStatus(t, "create", created, http.StatusCreated)
		ends[i].groupID = created.body["id"].(string)
		wantStatus(t, "link", post("admin", "/v2/"+end.kind+"-ingress-groups/link",
			map[string]any{end.kind + "_id": end.id, "ingress_group_id": ends[i].groupID}), http.StatusOK)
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
	rest := func(kind, id string) string { return "/v2/" + kind + "s/" + id + "/allowed-ingress-groups/search" }

	for _, end := range ends {
		require.Equal(t, []string{end.groupID}, restIDs("admin", rest(end.kind, end.id)))
		require.Equal(t, []string{end.groupID}, gqlIDs("admin", end.kind, end.id, "allowedIngressGroups"))
		require.Empty(t, restIDs("user", rest(end.kind, end.id)))
	}
	require.Empty(t, gqlIDs("admin", "project", project.UUID().String(), "usableIngressGroups"))

	for _, end := range ends {
		wantStatus(t, "unlink", post("admin", "/v2/"+end.kind+"-ingress-groups/unlink",
			map[string]any{end.kind + "_id": end.id, "ingress_group_id": end.groupID}), http.StatusOK)
		require.Empty(t, restIDs("admin", rest(end.kind, end.id)))
		require.Empty(t, gqlIDs("admin", end.kind, end.id, "allowedIngressGroups"))
	}
}
