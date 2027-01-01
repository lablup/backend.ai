package app_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// grant gives the user a role in the project of the fixture with the permissions.
func (f *accessTokenFixture) grant(user string, grants ...seed.Grant) {
	f.t.Helper()
	seed.NewRole(f.t, f.rows.pool, seed.Role{Scope: f.project.Runtime(), Users: []entity.UserID{f.users[user]}, Grants: grants})
}

// shareWithProject shares the ingress with the project, with the READ, and accepts the share.
func (f *accessTokenFixture) shareWithProject(ingressID string, project entity.ProjectID) {
	f.t.Helper()
	r := as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+ingressID+`","permissions":["read"],"recipient":{"project_id":"`+project.String()+`"}}`)
	wantStatus(f.t, "share", r, http.StatusCreated)
	r = as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares/"+r.body["id"].(string)+"/accept", "")
	wantStatus(f.t, "accept", r, http.StatusOK)
}

// ingressNodeQuery reads one ingress over GraphQL.
func (f *accessTokenFixture) ingressNodeQuery(user, ingressID string) answer {
	f.t.Helper()
	return f.gql(user, `query($id: UUID!) { ingress(id: $id) { entityId } }`, map[string]any{"id": ingressID})
}

// searchProject lists the tokens of a project over both APIs. body is the REST body; variables
// are the GraphQL ones.
func (f *accessTokenFixture) searchProject(user, project, body string, variables map[string]any) (answer, answer) {
	f.t.Helper()
	rest := f.rest(user, http.MethodPost, "projects/"+project+"/ingress-access-tokens/search", body)
	const query = `query($id: UUID!, $filter: IngressAccessTokenFilter, $orderBy: [IngressAccessTokenOrderBy!], $limit: Int, $offset: Int) {
		project(id: $id) { ingressAccessTokens(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) { totalCount items { ` + accessTokenFields + ` ingress { entityId } } } } }`
	if variables == nil {
		variables = map[string]any{}
	}
	variables["id"] = project
	gql := f.gql(user, query, variables)
	if gql.data != nil {
		gql.data, _ = gql.data["ingressAccessTokens"].(map[string]any)
	}
	return rest, gql
}

// totals checks the page and the total of the answers of both APIs, REST first.
func (f *accessTokenFixture) totals(step string, pages [2]answer, total int, want []string) {
	f.t.Helper()
	rest, gql := pages[0], pages[1]
	require.Equal(f.t, want, ids(f.t, rest), "%s: REST", step)
	require.Equal(f.t, want, ids(f.t, gql), "%s: GraphQL", step)
	require.EqualValues(f.t, total, rest.data["total_count"], "%s: REST total", step)
	require.EqualValues(f.t, total, gql.data["totalCount"], "%s: GraphQL total", step)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerSearchesIngressAccessTokensOfAProject(t *testing.T) {
	f := newAccessTokenFixture(t)
	day := 24 * time.Hour
	now := time.Now().UTC().Truncate(time.Second)
	// The token of the other project expires first of all, so it would take the first position.
	f.insert(f.hidden, new(now.Add(time.Hour)), false)
	expired := f.insert(f.deployment, new(now.Add(-day)), false)
	later := f.insert(f.deployment, new(now.Add(3*day)), false)
	sooner := f.insert(f.deployment, new(now.Add(day)), false)
	mid := f.insert(f.session, new(now.Add(2*day)), false)
	forever := f.insert(f.deployment, nil, true)
	f.exec(`UPDATE ingress_access_tokens SET user_id = $1 WHERE id = $2`, f.users["editor"].UUID(), sooner)

	f.grant("reader", seed.Grant{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead})
	// member reads the project and no ingress of it but the one shared with it.
	f.newUser("member")
	f.grant("member", seed.Grant{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead})
	// outsider reads the project and no ingress at all.
	f.grant("outsider", seed.Grant{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead})
	f.share(f.session, "member")

	// The admins of the project and of its domain.
	domain := entity.NewID[entity.DomainKind](f.rows.scan(`SELECT domain_id FROM projects WHERE id = $1`, f.project.UUID()))
	for name, scope := range map[string]entity.RuntimeID{"projectAdmin": f.project.Runtime(), "domainAdmin": domain.Runtime()} {
		f.newUser(name)
		seed.NewRole(t, f.rows.pool, seed.Role{Scope: scope, Users: []entity.UserID{f.users[name]}, Grants: []seed.Grant{
			{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionRead},
		}})
	}
	// The ingress of the other project is shared with this one, whose reader then reads it. It
	// is still not an ingress of this project.
	hidden := f.ingressNodeQuery("reader", f.hidden)
	require.NotEmpty(t, hidden.code)
	f.shareWithProject(f.hidden, f.project)
	hidden = f.ingressNodeQuery("reader", f.hidden)
	require.Empty(t, hidden.code)

	project := f.project.String()
	ascending := `"order_by":[{"expires_at":"asc"}]`
	order := func() map[string]any {
		return map[string]any{"orderBy": []any{map[string]any{"expiresAt": "ASC"}}}
	}
	all := []string{expired, sooner, mid, later, forever}
	for _, user := range []string{"reader", "admin", "monitor", "projectAdmin", "domainAdmin"} {
		rest, gql := f.searchProject(user, project, `{`+ascending+`}`, order())
		f.totals(user, [2]answer{rest, gql}, 5, all)
		for _, item := range gql.data["items"].([]any) {
			m := item.(map[string]any)
			require.Equal(t, m["ingressId"], m["ingress"].(map[string]any)["entityId"], user)
		}
		for _, item := range rest.data["items"].([]any) {
			m := item.(map[string]any)
			require.ElementsMatch(t, []string{"id", "ingress_id", "user_id", "expires_at", "created_at"}, keysOf(m), user)
		}
	}

	// The tokens of an ingress without READ are in no page, total or position.
	rest, gql := f.searchProject("member", project, `{`+ascending+`}`, order())
	f.totals("member", [2]answer{rest, gql}, 1, []string{mid})
	page := order()
	page["limit"], page["offset"] = 1, 1
	rest, gql = f.searchProject("member", project, `{`+ascending+`,"limit":1,"offset":1}`, page)
	f.totals("member, second page", [2]answer{rest, gql}, 1, []string{})
	rest, gql = f.searchProject("outsider", project, `{}`, nil)
	f.totals("outsider", [2]answer{rest, gql}, 0, []string{})

	// Without the READ of the project the search is forbidden, and a missing project answers the
	// same; a superadmin gets an empty page of it.
	missing := uuid.Must(uuid.NewV7()).String()
	for _, c := range []struct{ step, user, project string }{
		{"no READ of the project", "editor", project}, {"missing project", "reader", missing},
	} {
		rest, gql := f.searchProject(c.user, c.project, `{}`, nil)
		require.Equal(t, http.StatusForbidden, rest.status, "%s: code %q", c.step, rest.code)
		require.NotEmpty(t, gql.code, c.step)
		require.Nil(t, gql.data, c.step)
	}
	rest = f.rest("admin", http.MethodPost, "projects/"+missing+"/ingress-access-tokens/search", `{}`)
	require.Equal(t, []string{}, ids(t, rest))
	require.EqualValues(t, 0, rest.data["total_count"])

	// Filters by the user and the expiry.
	rest, gql = f.searchProject("reader", project, `{`+ascending+`,"filter":{"has_user":true}}`,
		map[string]any{"orderBy": []any{map[string]any{"expiresAt": "ASC"}}, "filter": map[string]any{"hasUser": true}})
	f.totals("with a user", [2]answer{rest, gql}, 1, []string{sooner})
	rest, gql = f.searchProject("reader", project, `{`+ascending+`,"filter":{"has_user":false}}`,
		map[string]any{"orderBy": []any{map[string]any{"expiresAt": "ASC"}}, "filter": map[string]any{"hasUser": false}})
	f.totals("without a user", [2]answer{rest, gql}, 4, []string{expired, mid, later, forever})
	when := now.Format(time.RFC3339)
	rest, gql = f.searchProject("reader", project, `{`+ascending+`,"filter":{"expires_at":{"after":"`+when+`"}}}`,
		map[string]any{"orderBy": []any{map[string]any{"expiresAt": "ASC"}}, "filter": map[string]any{"expiresAt": map[string]any{"after": when}}})
	f.totals("not expired", [2]answer{rest, gql}, 3, []string{sooner, mid, later})

	// Neither API has a field of the token text or the hash.
	for _, field := range []string{"token", "tokenHash"} {
		a := f.gql("admin", `query($id: UUID!) { project(id: $id) { ingressAccessTokens { items { `+field+` } } } }`, map[string]any{"id": project})
		require.Equal(t, http.StatusUnprocessableEntity, a.status, field)
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerFiltersIngressAccessTokensByUser(t *testing.T) {
	f := newAccessTokenFixture(t)
	day := 24 * time.Hour
	with := f.insert(f.deployment, new(time.Now().Add(day)), false)
	without := f.insert(f.deployment, new(time.Now().Add(day)), false)
	f.exec(`UPDATE ingress_access_tokens SET user_id = $1 WHERE id = $2`, f.users["editor"].UUID(), with)
	search := func(filter string, hasUser any) []string {
		rest := f.rest("reader", http.MethodPost, "ingresses/"+f.deployment+"/access-tokens/search", filter)
		variables := map[string]any{"id": f.deployment}
		if hasUser != nil {
			variables["filter"] = map[string]any{"hasUser": hasUser}
		}
		gql := f.gql("reader", `query($id: UUID!, $filter: IngressAccessTokenFilter) { ingress(id: $id) { accessTokens(filter: $filter) { totalCount items { fieldId } } } }`, variables)
		gql.data, _ = gql.data["accessTokens"].(map[string]any)
		require.Equal(t, ids(t, rest), ids(t, gql))
		require.EqualValues(t, len(ids(t, rest)), rest.data["total_count"])
		require.EqualValues(t, len(ids(t, gql)), gql.data["totalCount"])
		return ids(t, rest)
	}
	require.Equal(t, []string{with}, search(`{"filter":{"has_user":true}}`, true))
	require.Equal(t, []string{without}, search(`{"filter":{"has_user":false}}`, false))
	require.ElementsMatch(t, []string{with, without}, search(`{}`, nil))
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerAnswersTheIngressOfEachIngressFrontend(t *testing.T) {
	f := newAccessTokenFixture(t)
	// A second ingress on the deployment of f.deployment.
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: f.rows.scan(`SELECT entity_id FROM ingresses WHERE id = $1`, f.deployment)}
	second := f.ingressOf(f.rows.add(ingressFrontendRow{target: deployment, group: f.group, subdomain: "second", listen: 443, port: new(8001), state: "applied"}))
	f.rows.provision(entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: uuid.MustParse(second)}, f.project)
	f.insert(second, new(time.Now().Add(time.Hour)), false)
	f.insert(second, new(time.Now().Add(time.Hour)), false)
	// viewer reads the deployment and, of its ingresses, the one shared with it, which alone it
	// is listed the frontends of.
	f.newUser("viewer")
	f.grant("viewer", seed.Grant{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead})
	f.share(second, "viewer")

	const query = `query($id: UUID!) { deployment(id: $id) { ingressFrontends(limit: 100) { totalCount items { ingressId ingress { entityId accessTokens(limit: 1) { totalCount } } } } } }`
	read := func(user string, total int) map[string]any {
		body, err := json.Marshal(map[string]any{"query": query, "variables": map[string]any{"id": deployment.UUID}})
		require.NoError(t, err)
		r := as(t, user).do(http.MethodPost, f.base+"/admin/gql", string(body))
		require.NotContains(t, r.body, "errors", user)
		page := r.body["data"].(map[string]any)["deployment"].(map[string]any)["ingressFrontends"].(map[string]any)
		require.EqualValues(t, total, page["totalCount"], user)
		out := map[string]any{}
		for _, item := range page["items"].([]any) {
			m := item.(map[string]any)
			out[m["ingressId"].(string)] = m["ingress"]
		}
		return out
	}
	tokens := func(id string, n float64) map[string]any {
		return map[string]any{"entityId": id, "accessTokens": map[string]any{"totalCount": n}}
	}
	require.Equal(t, map[string]any{f.deployment: tokens(f.deployment, 0), second: tokens(second, 2)}, read("admin", 2))
	require.Equal(t, map[string]any{second: tokens(second, 2)}, read("viewer", 1))
	require.False(t, strings.Contains(f.logs.String(), "panic"))
}
