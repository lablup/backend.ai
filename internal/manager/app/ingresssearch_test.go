package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const ingressSearchFields = `entityId targetEntityType targetEntityId appName targetPort frontends { fieldId state }`

// searchIngresses runs one ingress search over both APIs, REST first. project is empty for the
// search of all ingresses. variables are the GraphQL ones.
func (f *accessTokenFixture) searchIngresses(user, project, body string, variables map[string]any) [2]answer {
	f.t.Helper()
	path, root, args := "ingresses/search", "adminIngresses", "filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset"
	if variables == nil {
		variables = map[string]any{}
	}
	filterType := "AdminIngressFilter"
	if project != "" {
		filterType = "IngressFilter"
	}
	declared := `$filter: ` + filterType + `, $orderBy: [IngressOrderBy!], $limit: Int, $offset: Int`
	query := `query(` + declared + `) { ` + root + `(` + args + `) { totalCount items { ` + ingressSearchFields + ` } } }`
	if project != "" {
		path = "projects/" + project + "/ingresses/search"
		query = `query($id: UUID!, ` + declared + `) { project(id: $id) { ingresses(` + args + `) { totalCount items { ` + ingressSearchFields + ` } } } }`
		variables["id"] = project
	}
	rest := f.rest(user, http.MethodPost, path, body)
	gql := f.gql(user, query, variables)
	if project != "" && gql.data != nil {
		gql.data, _ = gql.data["ingresses"].(map[string]any)
	}
	return [2]answer{rest, gql}
}

// entityIDs are the ingress ids of a page of either API, in its order.
func entityIDs(t *testing.T, a answer) []string {
	t.Helper()
	require.Empty(t, a.code)
	out := []string{}
	for _, item := range a.data["items"].([]any) {
		m := item.(map[string]any)
		id, ok := m["id"].(string)
		if !ok {
			id = m["entityId"].(string)
		}
		out = append(out, id)
	}
	return out
}

// foundIngresses checks the ingresses and the total of the answers of both APIs, in any order.
func (f *accessTokenFixture) foundIngresses(step string, pages [2]answer, want ...string) {
	f.t.Helper()
	for i, api := range []string{"REST", "GraphQL"} {
		require.ElementsMatch(f.t, want, entityIDs(f.t, pages[i]), "%s: %s", step, api)
		total := pages[i].data["total_count"]
		if i == 1 {
			total = pages[i].data["totalCount"]
		}
		require.EqualValues(f.t, len(want), total, "%s: %s total", step, api)
	}
}

func (f *accessTokenFixture) forbidden(step string, pages [2]answer) {
	f.t.Helper()
	require.Equal(f.t, http.StatusForbidden, pages[0].status, "%s: code %q", step, pages[0].code)
	require.NotEmpty(f.t, pages[1].code, step)
	require.Nil(f.t, pages[1].data, step)
}

// ownedBy makes an ingress of a new deployment that the project and the user own.
func (f *accessTokenFixture) ownedBy(user string) string {
	f.t.Helper()
	target := f.rows.scan(`SELECT entity_id FROM ingresses WHERE id = $1`, f.deployment)
	id := f.rows.scan(`INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id`, target)
	f.exec(`INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) VALUES ('deployment', $1, 8002, $2)`, target, id)
	require.NoError(f.t, dbtest.InTx(f.t, f.rows.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(f.t.Context(), tx, entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: id},
			[]entity.RuntimeID{f.project.Runtime(), f.users[user].Runtime()})
	}))
	return id.String()
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerSearchesIngresses(t *testing.T) {
	f := newAccessTokenFixture(t)
	// A second address of f.deployment, in a public group: one ingress with two addresses.
	public := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateway-groups",
		`{"name":"open","purpose":"public","network":"external","wildcard_domain":"open.example.com"}`)
	wantStatus(t, "public group", public, http.StatusCreated)
	f.exec(`WITH x AS (INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state)
		VALUES ($1, $2, 'two', 443, 'applied') RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT $2, 'two', id FROM x)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT $2, 443, id FROM x`,
		f.deployment, public.body["id"])

	project := entity.ProjectKind{}.Type()
	readProject := seed.Grant{On: project, Perm: rbac.PermissionRead}
	readIngress := seed.Grant{On: ingress.Kind{}.Type(), Perm: rbac.PermissionRead}
	domain := entity.NewID[entity.DomainKind](f.rows.scan(`SELECT domain_id FROM projects WHERE id = $1`, f.project.UUID()))
	for name, scope := range map[string]entity.RuntimeID{"projectAdmin": f.project.Runtime(), "domainAdmin": domain.Runtime()} {
		f.newUser(name)
		seed.NewRole(t, f.rows.pool, seed.Role{Scope: scope, Users: []entity.UserID{f.users[name]}, Grants: []seed.Grant{readProject, readIngress}})
	}
	for _, name := range []string{"member", "owner", "ingressSharee", "deploymentSharee"} {
		f.newUser(name)
		f.grant(name, readProject)
	}
	f.newUser("stranger")
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: f.users["owner"].Runtime(), Users: []entity.UserID{f.users["owner"]}, Grants: []seed.Grant{readIngress}})
	f.grant("reader", readProject)
	owned := f.ownedBy("owner")
	f.share(f.session, "ingressSharee")
	f.share(f.session, "stranger")
	target := f.rows.scan(`SELECT entity_id FROM ingresses WHERE id = $1`, f.deployment)
	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"deployment","target_entity_id":"`+target.String()+`","permissions":["read"],"recipient":{"user_id":"`+f.users["deploymentSharee"].String()+`"}}`)
	wantStatus(t, "share of the deployment", r, http.StatusCreated)
	wantStatus(t, "accept", as(t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares/"+r.body["id"].(string)+"/accept", ""), http.StatusOK)
	// The ingress of the other project is shared with this one. It is still not one of it.
	f.shareWithProject(f.hidden, f.project)
	require.Empty(t, f.ingressNodeQuery("reader", f.hidden).code)

	id := f.project.String()
	all := []string{f.deployment, f.session, f.addressless, f.deleting, f.endingDeployment, f.endingSession, owned}
	for _, user := range []string{"admin", "monitor", "reader", "projectAdmin", "domainAdmin"} {
		f.foundIngresses(user, f.searchIngresses(user, id, `{}`, nil), all...)
	}
	f.foundIngresses("member", f.searchIngresses("member", id, `{}`, nil))
	f.foundIngresses("owner", f.searchIngresses("owner", id, `{}`, nil), owned)
	f.foundIngresses("ingress sharee", f.searchIngresses("ingressSharee", id, `{}`, nil), f.session)
	f.foundIngresses("deployment sharee", f.searchIngresses("deploymentSharee", id, `{}`, nil))
	// An ingress the caller may not read takes no position.
	page := f.searchIngresses("ingressSharee", id, `{"limit":1,"offset":1}`, map[string]any{"limit": 1, "offset": 1})
	require.Equal(t, []string{}, entityIDs(t, page[0]))
	require.Equal(t, []string{}, entityIDs(t, page[1]))
	require.EqualValues(t, 1, page[0].data["total_count"])
	require.EqualValues(t, 1, page[1].data["totalCount"])

	// Without the READ of the project the search is forbidden, even with a shared ingress, and a
	// missing project answers the same.
	f.forbidden("stranger", f.searchIngresses("stranger", id, `{}`, nil))
	f.forbidden("missing project", f.searchIngresses("reader", uuid.Must(uuid.NewV7()).String(), `{}`, nil))

	// All ingresses are for a superadmin and a monitor.
	for _, user := range []string{"admin", "monitor"} {
		f.foundIngresses(user+" of all", f.searchIngresses(user, "", `{}`, nil), append([]string{f.hidden}, all...)...)
	}
	for _, user := range []string{"reader", "projectAdmin", "domainAdmin", "member", "owner", "ingressSharee", "deploymentSharee"} {
		f.forbidden(user+" of all", f.searchIngresses(user, "", `{}`, nil))
	}

	// One ingress holds both addresses, and it stays once the project may not use the group.
	f.exec(`DELETE FROM entity_ingress_gateway_group_relations WHERE entity_id = $1`, f.project.UUID())
	one := `{"filter":{"target_entity_type":{"equals":"deployment"},"target_port":{"equals":8000},"created_at":{"before":"` +
		f.createdAt(f.addressless) + `"}}}`
	got := f.searchIngresses("reader", id, one, map[string]any{"filter": map[string]any{
		"targetEntityType": map[string]any{"equals": "deployment"}, "targetPort": map[string]any{"equals": 8000},
		"createdAt": map[string]any{"before": f.createdAt(f.addressless)},
	}})
	f.foundIngresses("two addresses", got, f.deployment)
	require.Len(t, got[0].data["items"].([]any)[0].(map[string]any)["frontends"].([]any), 2)
	require.Len(t, got[1].data["items"].([]any)[0].(map[string]any)["frontends"].([]any), 2)
}

// createdAt is the creation time of the ingress as a filter takes it.
func (f *accessTokenFixture) createdAt(id string) string {
	f.t.Helper()
	var at time.Time
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT created_at FROM ingresses WHERE id = $1`, id).Scan(&at))
	return at.UTC().Format(time.RFC3339Nano)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerFiltersAndOrdersIngresses(t *testing.T) {
	f := newAccessTokenFixture(t)
	f.grant("reader", seed.Grant{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead})
	id := f.project.String()
	oldest := []string{f.deployment, f.session, f.addressless, f.deleting, f.endingDeployment, f.endingSession}
	sessions := []string{f.session, f.endingSession}
	deployments := []string{f.deployment, f.addressless, f.deleting, f.endingDeployment}

	for name, c := range map[string]struct {
		rest string
		gql  map[string]any
		want []string
	}{
		"session":     {`{"target_entity_type":{"equals":"session"}}`, map[string]any{"targetEntityType": map[string]any{"equals": "session"}}, sessions},
		"app name":    {`{"app_name":{"equals":"jupyter"}}`, map[string]any{"appName": map[string]any{"equals": "jupyter"}}, sessions},
		"not the app": {`{"app_name":{"not_equals":"jupyter"}}`, map[string]any{"appName": map[string]any{"notEquals": "jupyter"}}, deployments},
		"port":        {`{"target_port":{"equals":8000}}`, map[string]any{"targetPort": map[string]any{"equals": 8000}}, deployments},
		"not a port":  {`{"target_port":{"not_equals":8000}}`, map[string]any{"targetPort": map[string]any{"notEquals": 8000}}, sessions},
	} {
		got := f.searchIngresses("reader", id, `{"filter":`+c.rest+`}`, map[string]any{"filter": c.gql})
		require.ElementsMatch(t, c.want, entityIDs(t, got[0]), "%s: REST", name)
		require.ElementsMatch(t, c.want, entityIDs(t, got[1]), "%s: GraphQL", name)
	}

	// The search of all ingresses also combines filters; it holds that of the other project.
	allDeployments := append([]string{f.hidden}, deployments...)
	for name, c := range map[string]struct {
		rest string
		gql  map[string]any
		want []string
	}{
		"not": {`{"NOT":[{"target_entity_type":{"equals":"session"}}]}`, map[string]any{"NOT": []any{map[string]any{"targetEntityType": map[string]any{"equals": "session"}}}}, allDeployments},
		"or": {`{"OR":[{"app_name":{"equals":"jupyter"}},{"target_port":{"equals":8000}}]}`, map[string]any{"OR": []any{
			map[string]any{"appName": map[string]any{"equals": "jupyter"}}, map[string]any{"targetPort": map[string]any{"equals": 8000}},
		}}, append([]string{f.hidden}, oldest...)},
		"and": {`{"AND":[{"app_name":{"equals":"jupyter"}},{"target_port":{"equals":8000}}]}`, map[string]any{"AND": []any{
			map[string]any{"appName": map[string]any{"equals": "jupyter"}}, map[string]any{"targetPort": map[string]any{"equals": 8000}},
		}}, []string{}},
	} {
		got := f.searchIngresses("admin", "", `{"filter":`+c.rest+`}`, map[string]any{"filter": c.gql})
		require.ElementsMatch(t, c.want, entityIDs(t, got[0]), "%s: REST", name)
		require.ElementsMatch(t, c.want, entityIDs(t, got[1]), "%s: GraphQL", name)
	}

	ascending := f.searchIngresses("reader", id, `{"order_by":[{"created_at":"asc"}],"limit":2,"offset":1}`,
		map[string]any{"orderBy": []any{map[string]any{"createdAt": "ASC"}}, "limit": 2, "offset": 1})
	require.Equal(t, oldest[1:3], entityIDs(t, ascending[0]))
	require.Equal(t, oldest[1:3], entityIDs(t, ascending[1]))
	newest := f.searchIngresses("reader", id, `{"limit":1}`, map[string]any{"limit": 1})
	require.Equal(t, oldest[5:], entityIDs(t, newest[0]))
	require.Equal(t, oldest[5:], entityIDs(t, newest[1]))

	empty := f.searchIngresses("reader", id, `{"order_by":[]}`, map[string]any{"orderBy": []any{}})
	require.Equal(t, http.StatusBadRequest, empty[0].status)
	require.NotEmpty(t, empty[1].code)
	// The ingress of a deployment with no port is not of a port it is asked for.
	target := f.rows.scan(`SELECT entity_id FROM ingresses WHERE id = $1`, f.deployment)
	noPort := f.rows.scan(`INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id`, target)
	f.exec(`INSERT INTO ingress_backends (entity_type, entity_id, ingress_id) VALUES ('deployment', $1, $2)`, target, noPort)
	require.NoError(t, dbtest.InTx(t, f.rows.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: noPort},
			[]entity.RuntimeID{f.project.Runtime()})
	}))
	got := f.searchIngresses("reader", id, `{"filter":{"target_port":{"equals":8000}}}`,
		map[string]any{"filter": map[string]any{"targetPort": map[string]any{"equals": 8000}}})
	require.ElementsMatch(t, deployments, entityIDs(t, got[0]), "equals: REST")
	require.ElementsMatch(t, deployments, entityIDs(t, got[1]), "equals: GraphQL")
	got = f.searchIngresses("reader", id, `{"filter":{"target_port":{"not_equals":8000}}}`,
		map[string]any{"filter": map[string]any{"targetPort": map[string]any{"notEquals": 8000}}})
	withoutPort := append([]string{noPort.String()}, sessions...)
	require.ElementsMatch(t, withoutPort, entityIDs(t, got[0]), "not_equals: REST")
	require.ElementsMatch(t, withoutPort, entityIDs(t, got[1]), "not_equals: GraphQL")
}
