package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/manager/app"
)

// templateFrontendEnv saves session templates with a list of ingress frontends and creates
// sessions from them.
type templateFrontendEnv struct {
	sessionFrontendEnv
}

// item is an item of the list over REST.
func (e templateFrontendEnv) item(name string, group uuid.UUID) map[string]any {
	return map[string]any{"app_name": name, "ingress_gateway_group_id": group}
}

// template is the REST input of a session template; a nil list leaves ingress_frontends out.
func (e templateFrontendEnv) template(name string, items []any) map[string]any {
	out := map[string]any{
		"name": name, "session_type": "interactive", "cluster_mode": "single-node", "resource_group_id": e.w.Group,
		"kernel_groups": []any{map[string]any{
			"role": "main", "replica_count": 1, "image_id": e.w.Image,
			"resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}},
		}},
	}
	if items != nil {
		out["ingress_frontends"] = items
	}
	return out
}

func (e templateFrontendEnv) saved(body map[string]any) string {
	e.t.Helper()
	r := e.post("user", "/v2/session-templates", body)
	wantStatus(e.t, body["name"].(string), r, http.StatusCreated)
	return r.body["id"].(string)
}

func (e templateFrontendEnv) rest(method, path, body string) reply {
	e.t.Helper()
	return as(e.t, "user").do(method, e.base+app.APIPrefix+path, body)
}

// listed is the ingress_frontends of a template as it is read over REST.
func (e templateFrontendEnv) listed(template string) string {
	e.t.Helper()
	r := e.rest(http.MethodGet, "/v2/session-templates/"+template, "")
	wantStatus(e.t, "template", r, http.StatusOK)
	return e.text(r.body["ingress_frontends"])
}

// create creates a session from the template; more adds fields to the request.
func (e templateFrontendEnv) create(name, template string, more map[string]any) reply {
	e.t.Helper()
	body := map[string]any{"project_id": e.w.Project, "name": name, "session_template_id": template}
	for k, v := range more {
		body[k] = v
	}
	return e.post("user", "/v2/sessions", body)
}

func (e templateFrontendEnv) created(name, template string, more map[string]any) string {
	e.t.Helper()
	r := e.create(name, template, more)
	wantStatus(e.t, name, r, http.StatusCreated)
	return r.body["id"].(string)
}

func (e templateFrontendEnv) templates() (out int) {
	e.t.Helper()
	require.NoError(e.t, e.pool.QueryRow(e.t.Context(), "SELECT count(*) FROM session_templates").Scan(&out))
	return out
}

const templateFields = `id: entityId ingressFrontends { appName ingressGatewayGroupId }`

// A session made from a template has the groups of the template on its apps, every time the
// template is used, and a list of the request replaces that of the template.
func TestServerCreatesASessionWithTheIngressFrontendsOfATemplate(t *testing.T) {
	t.Parallel()
	e := templateFrontendEnv{newSessionFrontendEnv(t)}
	e.asProjectMember()
	listed := e.saved(e.template("listed", []any{e.item("web", e.allowed)}))
	require.JSONEq(t, `[{"app_name":"web","ingress_gateway_group_id":"`+e.allowed.String()+`"}]`, e.listed(listed))

	r := e.gql(`mutation ($input: CreateSessionTemplateInput!) { createSessionTemplate(input: $input) { `+templateFields+` } }`,
		map[string]any{"input": map[string]any{
			"name": "listed-gql", "sessionType": "INTERACTIVE", "clusterMode": "SINGLE_NODE", "resourceGroupId": e.w.Group,
			"kernelGroups": []any{map[string]any{
				"role": "main", "replicaCount": 1, "imageId": e.w.Image, "resourceSlots": []any{e.slot("cpu", "1")},
			}},
			"ingressFrontends": []any{map[string]any{"appName": "web", "ingressGatewayGroupId": e.allowed}},
		}})
	require.Nil(t, r.body["errors"], e.text(r.body))
	viaGQL := r.body["data"].(map[string]any)["createSessionTemplate"].(map[string]any)
	require.Contains(t, e.text(viaGQL), `"ingressGatewayGroupId":"`+e.allowed.String()+`"`)

	// A search reads the lists too.
	found := e.post("user", "/v2/session-templates/my/search", map[string]any{})
	wantStatus(t, "search", found, http.StatusOK)
	require.Len(t, found.body["items"], 2, e.text(found.body))
	for _, v := range found.body["items"].([]any) {
		require.Contains(t, e.text(v.(map[string]any)["ingress_frontends"]), e.allowed.String())
	}

	kept := []string{"web " + e.allowed.String()}
	for name, template := range map[string]string{"rest": listed, "gql": viaGQL["id"].(string)} {
		for _, id := range []string{e.created(name+"-first", template, nil), e.created(name+"-second", template, nil)} {
			require.Equal(t, kept, e.keptGroups(id), name)
			require.Empty(t, e.frontends(id), name)
			require.True(t, e.onAppStart(id), name)
		}
	}
	gql := e.gqlCreated(map[string]any{"projectId": e.w.Project, "name": "from-gql", "sessionTemplateId": listed})
	require.Equal(t, kept, e.keptGroups(gql))

	require.Equal(t, kept, e.keptGroups(e.created("null", listed, map[string]any{"ingress_frontends": nil})))
	replaced := e.created("replaced", listed, map[string]any{"ingress_frontends": []any{e.item("ttyd", e.allowed)}})
	require.Equal(t, []string{"ttyd " + e.allowed.String()}, e.keptGroups(replaced))
	emptied := e.created("emptied", listed, map[string]any{"ingress_frontends": []any{}})
	require.Empty(t, e.keptGroups(emptied))
	require.False(t, e.onAppStart(emptied))

	empty := e.saved(e.template("empty", []any{}))
	require.JSONEq(t, `[]`, e.listed(empty))
	id := e.created("of-empty", empty, nil)
	require.Empty(t, e.keptGroups(id))
	require.False(t, e.onAppStart(id))

	unspecified := e.saved(e.template("unspecified", nil))
	require.Equal(t, `null`, e.listed(unspecified))
	require.True(t, e.onAppStart(e.created("of-unspecified", unspecified, nil)))
}

// A template is saved with a group or an app a session cannot have; the create from it is
// refused and leaves nothing. A purge of a group a template names is not held.
func TestServerRefusesASessionWithTheIngressFrontendsOfATemplate(t *testing.T) {
	t.Parallel()
	e := templateFrontendEnv{newSessionFrontendEnv(t)}
	e.asProjectMember()
	closed := e.saved(e.template("closed", []any{e.item("web", e.closed)}))
	absent := e.saved(e.template("absent", []any{e.item("absent", e.allowed)}))
	gone := e.saved(e.template("gone", []any{e.item("web", e.allowed)}))
	before := e.left()

	for name, template := range map[string]string{"closed": closed, "absent": absent} {
		r := e.create(name, template, nil)
		wantStatus(t, name, r, http.StatusBadRequest)
		require.Contains(t, e.text(r.body), "ingress_frontends", name)
	}
	require.Equal(t, before, e.left())

	e.w.Exec(t, `DELETE FROM ingress_gateway_groups WHERE id = @id`, pgx.NamedArgs{"id": e.allowed})
	require.JSONEq(t, `[{"app_name":"web","ingress_gateway_group_id":null}]`, e.listed(gone))
	before = e.left()
	r := e.create("gone", gone, nil)
	wantStatus(t, "gone", r, http.StatusBadRequest)
	require.Contains(t, e.text(r.body), "deleted ingress gateway group")
	require.Equal(t, before, e.left())

	require.Empty(t, e.keptGroups(e.created("gone-replaced", gone, map[string]any{"ingress_frontends": []any{}})))
}

// A template takes no name and no port of an address, over either API, and checks its items.
func TestServerRejectsIngressFrontendsOfATemplate(t *testing.T) {
	t.Parallel()
	e := templateFrontendEnv{newSessionFrontendEnv(t)}
	e.asProjectMember()
	id := e.saved(e.template("kept", []any{e.item("web", e.allowed)}))
	stored, count := e.listed(id), e.templates()

	with := func(key string, value any) []any {
		out := e.item("web", e.allowed)
		out[key] = value
		return []any{out}
	}
	for name, items := range map[string][]any{
		"a name":          with("subdomain", "mine"),
		"a port":          with("port", 8443),
		"an enforcement":  with("port_enforcement", "strict"),
		"an app twice":    {e.item("web", e.allowed), e.item("web", e.closed)},
		"no group":        {map[string]any{"app_name": "web"}},
		"an absent group": {e.item("web", uuid.Must(uuid.NewV7()))},
	} {
		wantStatus(t, "create "+name, e.post("user", "/v2/session-templates", e.template("rejected", items)), http.StatusBadRequest)
		wantStatus(t, "update "+name, e.rest(http.MethodPatch, "/v2/session-templates/"+id,
			e.text(map[string]any{"ingress_frontends": items})), http.StatusBadRequest)
	}
	for _, key := range []string{"subdomain", "port", "portEnforcement"} {
		// The variable validation of gqlparser answers an unknown member with 422, before gqlgen
		// reads the input.
		list := []any{map[string]any{"appName": "web", "ingressGatewayGroupId": e.allowed, key: nil}}
		for mutation, variables := range map[string]map[string]any{
			`mutation ($input: CreateSessionTemplateInput!) { createSessionTemplate(input: $input) { name } }`: {
				"input": map[string]any{
					"name": "rejected", "sessionType": "INTERACTIVE", "clusterMode": "SINGLE_NODE",
					"kernelGroups": []any{map[string]any{"role": "main", "replicaCount": 1}}, "ingressFrontends": list,
				},
			},
			`mutation ($id: UUID!, $input: UpdateSessionTemplateInput!) { updateSessionTemplate(id: $id, input: $input) { name } }`: {
				"id": id, "input": map[string]any{"ingressFrontends": list},
			},
		} {
			r := e.post("user", "/admin/gql", map[string]any{"query": mutation, "variables": variables})
			wantStatus(t, key, r, http.StatusUnprocessableEntity)
			require.Contains(t, e.text(r.body), key)
		}
	}
	require.Equal(t, stored, e.listed(id))
	require.Equal(t, count, e.templates())
}

// An update keeps the list it leaves out, clears it with null and replaces it with a list.
func TestServerUpdatesTheIngressFrontendsOfATemplate(t *testing.T) {
	t.Parallel()
	e := templateFrontendEnv{newSessionFrontendEnv(t)}
	e.asProjectMember()
	web := `[{"app_name":"web","ingress_gateway_group_id":"` + e.allowed.String() + `"}]`
	ttyd := `[{"app_name":"ttyd","ingress_gateway_group_id":"` + e.allowed.String() + `"}]`

	id := e.saved(e.template("rest", []any{e.item("web", e.allowed)}))
	for _, c := range []struct{ body, want string }{
		{`{"tag":"x"}`, web},
		{`{"ingress_frontends":null}`, `null`},
		{`{"ingress_frontends":[]}`, `[]`},
		{`{"tag":"y"}`, `[]`},
		{`{"ingress_frontends":` + ttyd + `}`, ttyd},
	} {
		r := e.rest(http.MethodPatch, "/v2/session-templates/"+id, c.body)
		wantStatus(t, c.body, r, http.StatusOK)
		require.JSONEq(t, c.want, e.text(r.body["ingress_frontends"]), c.body)
		require.JSONEq(t, c.want, e.listed(id), c.body)
	}

	id = e.saved(e.template("gql", []any{e.item("web", e.allowed)}))
	for _, c := range []struct {
		input map[string]any
		want  string
	}{
		{map[string]any{"tag": "x"}, web},
		{map[string]any{"ingressFrontends": nil}, `null`},
		{map[string]any{"ingressFrontends": []any{}}, `[]`},
		{map[string]any{"ingressFrontends": []any{map[string]any{"appName": "ttyd", "ingressGatewayGroupId": e.allowed}}}, ttyd},
	} {
		r := e.gql(`mutation ($id: UUID!, $input: UpdateSessionTemplateInput!) { updateSessionTemplate(id: $id, input: $input) { `+templateFields+` } }`,
			map[string]any{"id": id, "input": c.input})
		require.Nil(t, r.body["errors"], e.text(r.body))
		require.JSONEq(t, c.want, e.listed(id), e.text(c.input))
	}
}
