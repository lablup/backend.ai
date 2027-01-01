package app_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// keepsPreviousAddressAndToken gives the pending frontend a previous address and an access token.
// No response holds them: the previous address was never opened, and no read answers a token.
func (f ingressFrontendFixture) keepsPreviousAddressAndToken() {
	f.t.Helper()
	require.NoError(f.t, dbtest.InTx(f.t, f.pool, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT ingress_gateway_group_id, 'gone', id FROM ingress_frontends WHERE id = $1`,
			`INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT ingress_gateway_group_id, 8081, id FROM ingress_frontends WHERE id = $1`,
			`UPDATE ingress_frontends SET previous_ingress_gateway_group_id = ingress_gateway_group_id, previous_subdomain = 'gone', previous_port = 8081 WHERE id = $1`,
			`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), sha256('secret'), now() + interval '1 day')`,
		} {
			if _, err := tx.Exec(f.t.Context(), sql, f.pending); err != nil {
				return err
			}
		}
		return nil
	}))
}

// restShape is a GraphQL ingress frontend as REST writes it.
func restShape(node map[string]any) map[string]any {
	out := make(map[string]any, len(node))
	for field, v := range node {
		var key strings.Builder
		for _, r := range field {
			if unicode.IsUpper(r) {
				key.WriteByte('_')
			}
			key.WriteRune(unicode.ToLower(r))
		}
		switch field {
		case "ingressGatewayGroupPurpose", "ingressGatewayGroupNetwork", "state":
			v = strings.ToLower(v.(string))
		}
		out[key.String()] = v
	}
	out["id"] = out["field_id"]
	delete(out, "field_id")
	return out
}

func restIDs(r reply) []string {
	var out []string
	for _, item := range r.body["items"].([]any) {
		out = append(out, item.(map[string]any)["id"].(string))
	}
	return out
}

func (f ingressFrontendFixture) get(token, id string) reply {
	f.t.Helper()
	return as(f.t, token).do(http.MethodGet, f.base+"/v2/ingress-frontends/"+id, "")
}

func (f ingressFrontendFixture) searchDeployment(token string, id uuid.UUID, body string) reply {
	f.t.Helper()
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/deployments/"+id.String()+"/ingress-frontends/search", body)
}

func (f ingressFrontendFixture) searchGroup(token string, id uuid.UUID, body string) reply {
	f.t.Helper()
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/ingress-gateway-groups/"+id.String()+"/ingress-frontends/search", body)
}

// graphqlNodes reads the frontends of the parent over GraphQL, in the shape of REST.
func (f ingressFrontendFixture) graphqlNodes(token, parent string, id uuid.UUID) []any {
	f.t.Helper()
	body, err := json.Marshal(map[string]any{
		"query":     `query($id: UUID!) { ` + parent + `(id: $id) { ingressFrontends(orderBy: [{port: ASC}]) { items { ` + ingressFrontendFields + ` } } } }`,
		"variables": map[string]any{"id": id},
	})
	require.NoError(f.t, err)
	r := as(f.t, token).do(http.MethodPost, f.base+"/admin/gql", string(body))
	wantStatus(f.t, parent, r, http.StatusOK)
	require.Nil(f.t, r.body["errors"], "%v", r.body)
	page := r.body["data"].(map[string]any)[parent].(map[string]any)["ingressFrontends"].(map[string]any)
	var out []any
	for _, item := range page["items"].([]any) {
		out = append(out, restShape(item.(map[string]any)))
	}
	return out
}

func TestServerServesIngressFrontendsOverREST(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.readsIngresses()
	f.keepsPreviousAddressAndToken()
	const byPort = `{"order_by":[{"port":"asc"}]}`

	// A search of a deployment answers what GraphQL answers, with no other field.
	page := f.searchDeployment("user", f.mine.UUID, byPort)
	wantStatus(t, "search of a deployment", page, http.StatusOK)
	require.Equal(t, []string{f.pending, f.failed}, restIDs(page))
	require.EqualValues(t, 2, page.body["total_count"])
	items := page.body["items"].([]any)
	require.Equal(t, f.graphqlNodes("user", "deployment", f.mine.UUID), items)
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	for field, want := range map[string]any{
		"entity_type": "deployment", "entity_id": f.mine.UUID.String(), "app_name": nil, "target_port": 8000.0,
		"ingress_gateway_group_id": f.web.String(), "ingress_gateway_group_name": "web", "ingress_gateway_group_purpose": "public", "ingress_gateway_group_network": "external",
		"subdomain": "a", "port": 443.0, "url": nil, "state": "pending", "failure_reason": nil,
	} {
		require.Equal(t, want, first[field], field)
	}
	require.Equal(t, "failed", second["state"])
	require.Equal(t, "no ingress gateway in the cluster", second["failure_reason"])
	require.ElementsMatch(t, strings.Fields(`id ingress_id entity_type entity_id app_name target_port ingress_gateway_group_id ingress_gateway_group_name
		ingress_gateway_group_purpose ingress_gateway_group_network subdomain port url state failure_reason changed_at created_at updated_at
		ingress_gateway previous_address`),
		keys(first))

	// The filter, the order, the limit and the offset.
	for name, c := range map[string]struct {
		body  string
		want  []string
		total int
	}{
		"state":          {`{"filter":{"state":{"equals":"failed"}}}`, []string{f.failed}, 1},
		"state not in":   {`{"filter":{"state":{"not_in":["failed"]}}}`, []string{f.pending}, 1},
		"id":             {`{"filter":{"id":{"equals":"` + f.failed + `"}}}`, []string{f.failed}, 1},
		"group":          {`{"filter":{"ingress_gateway_group_id":{"equals":"` + f.vpn.String() + `"}}}`, []string{f.failed}, 1},
		"subdomain":      {`{"filter":{"subdomain":{"equals":"a"}}}`, []string{f.pending}, 1},
		"port":           {`{"filter":{"port":{"greater_than":443}}}`, []string{f.failed}, 1},
		"created at":     {`{"filter":{"created_at":{"before":"2000-01-01T00:00:00Z"}}}`, nil, 0},
		"default order":  {``, []string{f.failed, f.pending}, 2},
		"subdomain desc": {`{"order_by":[{"subdomain":"desc"}]}`, []string{f.failed, f.pending}, 2},
		"created at asc": {`{"order_by":[{"created_at":"asc"}]}`, []string{f.pending, f.failed}, 2},
		"state desc":     {`{"order_by":[{"state":"desc"}]}`, []string{f.pending, f.failed}, 2},
		"state asc":      {`{"order_by":[{"state":"asc"}]}`, []string{f.failed, f.pending}, 2},
		"limit":          {`{"order_by":[{"port":"asc"}],"limit":1}`, []string{f.pending}, 2},
		"offset":         {`{"order_by":[{"port":"asc"}],"offset":1}`, []string{f.failed}, 2},
	} {
		body := c.body
		if body == "" {
			body = `{}`
		}
		r := f.searchDeployment("user", f.mine.UUID, body)
		wantStatus(t, name, r, http.StatusOK)
		require.Equal(t, c.want, restIDs(r), name)
		require.EqualValues(t, c.total, r.body["total_count"], name)
	}

	// An input the search cannot take is a bad request.
	for name, body := range map[string]string{
		"enum value":     `{"filter":{"state":{"equals":"gone"}}}`,
		"empty in":       `{"filter":{"state":{"in":[]}}}`,
		"uuid":           `{"filter":{"id":{"equals":"x"}}}`,
		"port":           `{"filter":{"port":{"equals":"x"}}}`,
		"empty order":    `{"order_by":[]}`,
		"no order key":   `{"order_by":[{}]}`,
		"two order keys": `{"order_by":[{"port":"asc","state":"asc"}]}`,
		"direction":      `{"order_by":[{"port":"up"}]}`,
		"limit":          `{"limit":-1}`,
		"offset":         `{"offset":-1}`,
	} {
		wantStatus(t, name, f.searchDeployment("user", f.mine.UUID, body), http.StatusBadRequest)
		wantStatus(t, name, f.searchGroup("user", f.web, body), http.StatusBadRequest)
	}

	// A get answers a frontend whose ingress the caller reads.
	got := f.get("user", f.pending)
	wantStatus(t, "get", got, http.StatusOK)
	require.Equal(t, first, got.body)
	got = f.get("user", f.ofSession)
	wantStatus(t, "get of a session", got, http.StatusOK)
	require.Equal(t, "session", got.body["entity_type"])
	require.Equal(t, "jupyter", got.body["app_name"])
	require.Nil(t, got.body["target_port"])

	// Without the READ of the ingress the get, and without the READ of the target the search,
	// answer as for a missing id.
	refused, missing := f.get("user", f.hidden), f.get("user", uuid.Must(uuid.NewV7()).String())
	wantStatus(t, "get of an unreadable one", refused, http.StatusBadRequest)
	require.Equal(t, "ingress-frontend_read_bad-request", refused.body["error_code"])
	require.Equal(t, refused, missing)
	wantStatus(t, "get of a missing id as superadmin", f.get("admin", uuid.Must(uuid.NewV7()).String()), http.StatusNotFound)
	refused, missing = f.searchDeployment("user", f.theirs.UUID, byPort), f.searchDeployment("user", uuid.Must(uuid.NewV7()), byPort)
	wantStatus(t, "search of an unreadable deployment", refused, http.StatusForbidden)
	require.Equal(t, refused, missing)

	// A search of a group leaves out the frontends of ingresses the caller may not read.
	visible := f.searchGroup("user", f.web, byPort)
	wantStatus(t, "search of a group", visible, http.StatusOK)
	require.Equal(t, []string{f.pending}, restIDs(visible))
	require.EqualValues(t, 1, visible.body["total_count"])
	require.Equal(t, f.graphqlNodes("user", "ingressGatewayGroup", f.web), visible.body["items"].([]any))
	all := f.searchGroup("admin", f.web, byPort)
	wantStatus(t, "search of a group as superadmin", all, http.StatusOK)
	require.ElementsMatch(t, []string{f.pending, f.hidden}, restIDs(all))

	// After the allowed use of the project stops, a superadmin still finds its frontends.
	require.NoError(t, dbtest.InTx(t, f.pool, func(tx pgx.Tx) error {
		_, err := row.PurgeRelation(t.Context(), graph.New(), tx, f.use)
		return err
	}))
	wantStatus(t, "search of a group no longer allowed", f.searchGroup("user", f.web, byPort), http.StatusForbidden)
	all = f.searchGroup("admin", f.web, byPort)
	wantStatus(t, "search of a group as superadmin", all, http.StatusOK)
	ids := restIDs(all)
	slices.Sort(ids)
	require.Equal(t, []string{f.pending, f.hidden}, ids)
	require.Equal(t, "web", f.get("user", f.pending).body["ingress_gateway_group_name"])
}

func (f ingressFrontendFixture) searchProject(token string, id uuid.UUID, body string) reply {
	f.t.Helper()
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/projects/"+id.String()+"/ingress-frontends/search", body)
}

func TestServerSearchesIngressFrontendsOfAProject(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.readsIngresses()
	f.keepsPreviousAddressAndToken()
	const byPort = `{"order_by":[{"port":"asc"}]}`
	project := f.project.UUID()

	page := f.searchProject("user", project, byPort)
	wantStatus(t, "search of a project", page, http.StatusOK)
	require.Equal(t, []string{f.pending, f.failed, f.ofSession}, restIDs(page))
	require.EqualValues(t, 3, page.body["total_count"])
	require.Equal(t, f.graphqlNodes("user", "project", project), page.body["items"].([]any))
	require.NotContains(t, page.body["items"].([]any)[0].(map[string]any), "token_hash")

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"entity type":   {`{"filter":{"entity_type":{"equals":"session"}}}`, []string{f.ofSession}},
		"purpose":       {`{"filter":{"ingress_gateway_group_purpose":{"equals":"public"}}}`, []string{f.pending}},
		"purpose in":    {`{"filter":{"ingress_gateway_group_purpose":{"in":["public"]}},"order_by":[{"port":"asc"}]}`, []string{f.pending}},
		"all three":     {`{"filter":{"entity_type":{"equals":"deployment"},"ingress_gateway_group_purpose":{"equals":"authenticated"},"state":{"equals":"failed"}}}`, []string{f.failed}},
		"second of all": {`{"order_by":[{"port":"asc"}],"limit":1,"offset":1}`, []string{f.failed}},
	} {
		r := f.searchProject("user", project, c.body)
		wantStatus(t, name, r, http.StatusOK)
		require.Equal(t, c.want, restIDs(r), name)
	}
	wantStatus(t, "unknown purpose", f.searchProject("user", project, `{"filter":{"ingress_gateway_group_purpose":{"equals":"x"}}}`), http.StatusBadRequest)
	wantStatus(t, "empty in", f.searchProject("user", project, `{"filter":{"ingress_gateway_group_purpose":{"in":[]}}}`), http.StatusBadRequest)
	refused := f.searchProject("user", uuid.Must(uuid.NewV7()), byPort)
	wantStatus(t, "search of an unreadable project", refused, http.StatusForbidden)

	// GraphQL takes the same filters.
	body := `{"query":"{ project(id: \"` + project.String() + `\") { ingressFrontends(filter: {entityType: {equals: \"deployment\"}, ingressGatewayGroupPurpose: {equals: AUTHENTICATED}, state: {equals: FAILED}}) { totalCount items { fieldId } } } }"}`
	r := as(t, "user").do(http.MethodPost, f.base+"/admin/gql", body)
	wantStatus(t, "filtered query", r, http.StatusOK)
	require.Nil(t, r.body["errors"], "%v", r.body)
	require.Equal(t, map[string]any{"totalCount": 1.0, "items": []any{map[string]any{"fieldId": f.failed}}},
		r.body["data"].(map[string]any)["project"].(map[string]any)["ingressFrontends"])
}

func (f ingressFrontendFixture) searchSession(token string, id uuid.UUID, body string) reply {
	f.t.Helper()
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/sessions/"+id.String()+"/ingress-frontends/search", body)
}

func TestServerSearchesIngressFrontendsOfASession(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.readsIngresses()
	const byPort = `{"order_by":[{"port":"asc"}]}`

	page := f.searchSession("user", f.session.UUID, byPort)
	wantStatus(t, "search of a session", page, http.StatusOK)
	require.Equal(t, []string{f.ofSession}, restIDs(page))
	require.EqualValues(t, 1, page.body["total_count"])
	item := page.body["items"].([]any)[0].(map[string]any)
	require.Equal(t, "applied", item["state"])
	require.Equal(t, f.vpn.String(), item["ingress_gateway_group_id"])
	require.Equal(t, "jupyter", item["app_name"])
	require.Equal(t, f.graphqlNodes("user", "session", f.session.UUID), page.body["items"].([]any))

	// Without the READ of the session the search answers as for a missing id, with no id or count.
	refused := f.searchSession("user", f.theirSession.UUID, byPort)
	wantStatus(t, "search of an unreadable session", refused, http.StatusForbidden)
	require.Equal(t, refused, f.searchSession("user", uuid.Must(uuid.NewV7()), byPort))
	require.NotContains(t, refused.body, "total_count")
	require.NotContains(t, refused.body, "items")
	body := `{"query":"{ session(id: \"` + f.theirSession.UUID.String() + `\") { ingressFrontends { totalCount items { fieldId } } } }"}`
	r := as(t, "user").do(http.MethodPost, f.base+"/admin/gql", body)
	wantStatus(t, "query of an unreadable session", r, http.StatusOK)
	require.NotNil(t, r.body["errors"], "%v", r.body)
	require.Equal(t, map[string]any{"session": nil}, r.body["data"])
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
