package app_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
)

// sessionFrontendEnv creates sessions with a list of ingress frontends. The image has an HTTP
// app `web` and a TCP app `db` besides the built-in `ttyd`.
type sessionFrontendEnv struct {
	recipeStartEnv
	t *testing.T
	// allowed has the ports 8443 to 8445 and is allowed to the project; closed is not.
	allowed, closed uuid.UUID
}

func newSessionFrontendEnv(t *testing.T) sessionFrontendEnv {
	t.Helper()
	e := sessionFrontendEnv{recipeStartEnv: newRecipeStartEnv(t), t: t}
	group := func(name string) uuid.UUID {
		r := e.post("admin", "/v2/ingress-gateway-groups", map[string]any{
			"name": name, "purpose": "authenticated", "network": "internal", "wildcard_domain": name + ".example.com",
			"https_ports": []any{8443, 8444, 8445},
		})
		wantStatus(t, name, r, http.StatusCreated)
		return uuid.MustParse(r.body["id"].(string))
	}
	e.allowed, e.closed = group("allowed"), group("closed")
	e.w.Exec(t, `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, h.entity_type, h.entity_id FROM (
			SELECT 'domain' AS entity_type, domain_id AS entity_id FROM projects WHERE id = @project
			UNION ALL SELECT 'project', @project) h`, pgx.NamedArgs{"group": e.allowed, "project": e.w.Project})
	e.w.Exec(t, `UPDATE images SET labels = (labels::jsonb || '{"ai.backend.service-ports": "web:http:8080,db:tcp:5432"}')::json WHERE id = @id`,
		pgx.NamedArgs{"id": e.w.Image})
	return e
}

// asProjectMember leaves the user the roles the seed files give a member of a project: those of
// the project member on the project and of the owner on the user.
func (e sessionFrontendEnv) asProjectMember() {
	e.t.Helper()
	presets, err := roleseed.Read("../../../seeds/manager/role_preset")
	require.NoError(e.t, err)
	user := entity.NewID[entity.UserKind](e.w.User)
	e.w.Exec(e.t, `DELETE FROM role_user_relations WHERE user_id = @id`, pgx.NamedArgs{"id": e.w.User})
	for name, scope := range map[string]entity.RuntimeID{
		"project_member": entity.NewID[entity.ProjectKind](e.w.Project).Runtime(),
		"user_owner":     user.Runtime(),
	} {
		var grants []seed.Grant
		for _, p := range presets {
			if p.Name != name {
				continue
			}
			for _, item := range p.Permissions {
				grants = append(grants, seed.Grant{On: entity.Type(item.EntityType), Perm: item.Bit})
			}
		}
		require.NotEmpty(e.t, grants, name)
		seed.NewRole(e.t, e.pool, seed.Role{Scope: scope, Users: []entity.UserID{user}, Grants: grants})
	}
}

// body is the REST input of a session; a nil list leaves ingress_frontends out.
func (e sessionFrontendEnv) body(name string, items []any) map[string]any {
	out := map[string]any{
		"project_id": e.w.Project, "resource_group_id": e.w.Group, "name": name, "image_id": e.w.Image,
		"resources": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}},
	}
	if items != nil {
		out["ingress_frontends"] = items
	}
	return out
}

// input is body of the GraphQL input.
func (e sessionFrontendEnv) input(name string, items []any) map[string]any {
	out := map[string]any{
		"projectId": e.w.Project, "resourceGroupId": e.w.Group, "name": name, "imageId": e.w.Image,
		"resources": []any{e.slot("cpu", "1")},
	}
	if items != nil {
		out["ingressFrontends"] = items
	}
	return out
}

func (e sessionFrontendEnv) gql(query string, variables map[string]any) reply {
	e.t.Helper()
	r := e.post("user", "/admin/gql", map[string]any{"query": query, "variables": variables})
	wantStatus(e.t, "graphql", r, http.StatusOK)
	return r
}

const createSessionMutation = `mutation ($input: CreateSessionInput!) { createSession(input: $input) { entityId apps { name ingressGatewayGroupId } } }`

// restCreated is the id of a session created over REST.
func (e sessionFrontendEnv) restCreated(body map[string]any) string {
	e.t.Helper()
	r := e.post("user", "/v2/sessions", body)
	wantStatus(e.t, body["name"].(string), r, http.StatusCreated)
	return r.body["id"].(string)
}

func (e sessionFrontendEnv) gqlCreated(input map[string]any) string {
	e.t.Helper()
	r := e.gql(createSessionMutation, map[string]any{"input": input})
	require.Nil(e.t, r.body["errors"], e.text(r.body))
	return r.body["data"].(map[string]any)["createSession"].(map[string]any)["entityId"].(string)
}

// frontends reads the frontends of a session as `app port state`.
func (e sessionFrontendEnv) frontends(session string) []string {
	e.t.Helper()
	r := e.post("user", "/v2/sessions/"+session+"/ingress-frontends/search", map[string]any{})
	wantStatus(e.t, "frontends", r, http.StatusOK)
	out := []string{}
	for _, v := range r.body["items"].([]any) {
		f := v.(map[string]any)
		out = append(out, f["app_name"].(string)+" "+e.text(f["port"])+" "+f["state"].(string))
	}
	slices.Sort(out)
	return out
}

// keptGroups reads the apps of a session that keep a group, as `app group`, over REST.
func (e sessionFrontendEnv) keptGroups(session string) []string {
	e.t.Helper()
	r := as(e.t, "user").do(http.MethodGet, e.base+app.APIPrefix+"/v2/sessions/"+session, "")
	wantStatus(e.t, "session", r, http.StatusOK)
	require.Equal(e.t, "pending", r.body["state"])
	out := []string{}
	for _, v := range r.body["apps"].([]any) {
		a := v.(map[string]any)
		if a["ingress_gateway_group_id"] != nil {
			out = append(out, a["name"].(string)+" "+a["ingress_gateway_group_id"].(string))
		}
	}
	return out
}

func (e sessionFrontendEnv) onAppStart(session string) (out bool) {
	e.t.Helper()
	require.NoError(e.t, e.pool.QueryRow(e.t.Context(), `SELECT ingress_on_app_start FROM sessions WHERE id = $1`, session).Scan(&out))
	return out
}

// left counts the rows a create of a session writes.
func (e sessionFrontendEnv) left() []int {
	e.t.Helper()
	var out []int
	for _, from := range []string{"sessions", "session_apps", "ingresses", "ingress_frontends", "virtual_entities"} {
		var n int
		require.NoError(e.t, e.pool.QueryRow(e.t.Context(), "SELECT count(*) FROM "+from).Scan(&n))
		out = append(out, n)
	}
	return out
}

// A project member creates sessions with ingress frontends over both APIs and reads them while
// the session is pending.
func TestServerCreatesASessionWithIngressFrontends(t *testing.T) {
	t.Parallel()
	e := newSessionFrontendEnv(t)
	e.asProjectMember()
	item := func(name string, more map[string]any) []any {
		out := map[string]any{"app_name": name, "ingress_gateway_group_id": e.allowed}
		for k, v := range more {
			out[k] = v
		}
		return []any{out}
	}
	itemGQL := func(name string, more map[string]any) []any {
		out := map[string]any{"appName": name, "ingressGatewayGroupId": e.allowed}
		for k, v := range more {
			out[k] = v
		}
		return []any{out}
	}

	// A name opens the address with the session.
	for _, id := range []string{
		e.restCreated(e.body("rest-named", item("ttyd", map[string]any{"subdomain": "rest-named"}))),
		e.gqlCreated(e.input("gql-named", itemGQL("ttyd", map[string]any{"subdomain": "gql-named"}))),
	} {
		require.Equal(t, []string{"ttyd 443 pending"}, e.frontends(id))
		require.Empty(t, e.keptGroups(id))
		require.True(t, e.onAppStart(id))
	}

	// A group alone is kept on the app.
	group := []string{"web " + e.allowed.String()}
	for _, id := range []string{
		e.restCreated(e.body("rest-group", item("web", nil))),
		e.gqlCreated(e.input("gql-group", itemGQL("web", nil))),
	} {
		require.Equal(t, group, e.keptGroups(id))
		require.Empty(t, e.frontends(id))
	}
	read := e.gql(createSessionMutation, map[string]any{"input": e.input("gql-read", itemGQL("web", nil))})
	require.Nil(t, read.body["errors"], e.text(read.body))
	require.Contains(t, e.text(read.body["data"]), `"ingressGatewayGroupId":"`+e.allowed.String()+`"`)

	// A list left out is apart from an empty one.
	for _, c := range []struct {
		id   string
		want bool
	}{
		{e.restCreated(e.body("rest-left-out", nil)), true},
		{e.gqlCreated(e.input("gql-left-out", nil)), true},
		{e.restCreated(e.body("rest-empty", []any{})), false},
		{e.gqlCreated(e.input("gql-empty", []any{})), false},
	} {
		require.Equal(t, c.want, e.onAppStart(c.id), c.id)
		require.Empty(t, e.frontends(c.id))
		require.Empty(t, e.keptGroups(c.id))
	}

	// A null list is one left out.
	null := e.body("rest-null", nil)
	null["ingress_frontends"] = nil
	nullGQL := e.input("gql-null", nil)
	nullGQL["ingressFrontends"] = nil
	require.True(t, e.onAppStart(e.restCreated(null)))
	require.True(t, e.onAppStart(e.gqlCreated(nullGQL)))

	// A preferred port in use takes another of the pool.
	e.restCreated(e.body("holder", item("ttyd", map[string]any{"port": 8443, "subdomain": "held"})))
	preferred := map[string]any{"port": 8443, "port_enforcement": "preferred"}
	require.Equal(t, []string{"ttyd 8444 pending"}, e.frontends(e.restCreated(e.body("rest-preferred", item("ttyd", preferred)))))
	preferredGQL := map[string]any{"port": 8443, "portEnforcement": "PREFERRED"}
	require.Equal(t, []string{"web 8445 pending"}, e.frontends(e.gqlCreated(e.input("gql-preferred", itemGQL("web", preferredGQL)))))

	// A create of several sessions answers for each item.
	r := e.post("user", "/v2/sessions/partial-bulk-create", map[string]any{"items": []any{
		e.body("bulk-ok", item("ttyd", map[string]any{"subdomain": "bulk"})),
		e.body("bulk-refused", item("db", nil)),
	}})
	wantStatus(t, "bulk", r, http.StatusOK)
	require.Len(t, r.body["successes"], 1, e.text(r.body))
	require.Len(t, r.body["failed"], 1, e.text(r.body))
	require.Equal(t, []string{"ttyd 443 pending"}, e.frontends(r.body["successes"].([]any)[0].(map[string]any)["id"].(string)))
	r = e.gql(`mutation ($input: PartialBulkCreateSessionInput!) { partialBulkCreateSession(input: $input) { successes { entityId } failed { index message } } }`,
		map[string]any{"input": map[string]any{"items": []any{
			e.input("gql-bulk-refused", itemGQL("db", nil)),
			e.input("gql-bulk-ok", itemGQL("ttyd", map[string]any{"subdomain": "gql-bulk"})),
		}}})
	require.Nil(t, r.body["errors"], e.text(r.body))
	payload := r.body["data"].(map[string]any)["partialBulkCreateSession"].(map[string]any)
	require.Len(t, payload["successes"], 1, e.text(payload))
	require.Contains(t, e.text(payload["failed"]), `"index":0`)

	// A recipe does not write the list; that of the request applies.
	recipeID := e.made("plain", "session", map[string]any{"imageId": e.w.Image, "resources": []any{e.slot("cpu", "1")}}, []any{},
		e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
	id := e.restCreated(map[string]any{
		"project_id": e.w.Project, "name": "recipe", "recipe": map[string]any{"recipe_id": recipeID},
		"ingress_frontends": item("ttyd", map[string]any{"subdomain": "recipe"}),
	})
	require.Equal(t, []string{"ttyd 443 pending"}, e.frontends(id))
}

// A create that a frontend refuses names the field of the item and leaves nothing.
func TestServerRefusesASessionWithItsIngressFrontends(t *testing.T) {
	t.Parallel()
	e := newSessionFrontendEnv(t)
	e.asProjectMember()
	holder := map[string]any{"app_name": "ttyd", "ingress_gateway_group_id": e.allowed, "port": 8443, "subdomain": "held"}
	e.restCreated(e.body("holder", []any{holder}))
	before := e.left()

	type item struct {
		app   string
		group uuid.UUID
		more  map[string]any
	}
	rest := func(items []item) []any {
		out := []any{}
		for _, v := range items {
			m := map[string]any{"app_name": v.app, "ingress_gateway_group_id": v.group}
			for k, x := range v.more {
				m[k] = x
			}
			out = append(out, m)
		}
		return out
	}
	graphql := func(items []item) []any {
		names := map[string]string{"port": "port", "subdomain": "subdomain", "port_enforcement": "portEnforcement"}
		out := []any{}
		for _, v := range items {
			m := map[string]any{"appName": v.app, "ingressGatewayGroupId": v.group}
			for k, x := range v.more {
				if k == "port_enforcement" {
					x = "STRICT"
				}
				m[names[k]] = x
			}
			out = append(out, m)
		}
		return out
	}
	for name, c := range map[string]struct {
		items          []item
		status         int
		field, inGraph string
	}{
		"a port in use": {
			[]item{{"web", e.allowed, map[string]any{"port": 8443, "port_enforcement": "strict"}}}, http.StatusConflict,
			"ingress_frontends[0].port", "ingressFrontends[0].port",
		},
		"a name in use": {
			[]item{{"web", e.allowed, map[string]any{"subdomain": "held"}}}, http.StatusConflict,
			"ingress_frontends[0].subdomain", "ingressFrontends[0].subdomain",
		},
		"a port outside the pool": {
			[]item{{"web", e.allowed, map[string]any{"port": 9999}}}, http.StatusBadRequest,
			"ingress_frontends[0]", "ingressFrontends[0]",
		},
		"a group that is not allowed": {
			[]item{{"ttyd", e.allowed, nil}, {"web", e.closed, nil}}, http.StatusBadRequest,
			"ingress_frontends[1].ingress_gateway_group_id", "ingressFrontends[1].ingressGatewayGroupId",
		},
		"an app the session does not have": {
			[]item{{"ttyd", e.allowed, nil}, {"none", e.allowed, nil}}, http.StatusBadRequest,
			"ingress_frontends[1].app_name", "ingressFrontends[1].appName",
		},
		"a TCP app": {
			[]item{{"db", e.allowed, map[string]any{"subdomain": "db"}}}, http.StatusBadRequest,
			"ingress_frontends[0].app_name", "ingressFrontends[0].appName",
		},
		"an app named twice with its group alone": {
			[]item{{"web", e.allowed, nil}, {"web", e.closed, nil}}, http.StatusBadRequest,
			"ingress_frontends[1].app_name", "ingressFrontends[1].appName",
		},
	} {
		r := e.post("user", "/v2/sessions", e.body("refused", rest(c.items)))
		wantStatus(t, name, r, c.status)
		require.Equal(t, c.field, r.body["data"].(map[string]any)["errors"].([]any)[0].(map[string]any)["field"], name)
		gql := e.gql(createSessionMutation, map[string]any{"input": e.input("refused", graphql(c.items))})
		require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], name)
		require.Equal(t, c.inGraph, gqlExtensions(t, gql)["errors"].([]any)[0].(map[string]any)["field"], name)
		require.Equal(t, before, e.left(), name)
	}

	// An app name of no character or of more than 256 is refused by the input.
	for name, appName := range map[string]string{"an empty app name": "", "a long app name": strings.Repeat("a", 257)} {
		items := []item{{appName, e.allowed, nil}}
		r := e.post("user", "/v2/sessions", e.body("refused", rest(items)))
		wantStatus(t, name, r, http.StatusBadRequest)
		require.Contains(t, e.text(r.body), "ingress_frontends[0].app_name", name)
		gql := e.gql(createSessionMutation, map[string]any{"input": e.input("refused", graphql(items))})
		require.Contains(t, e.text(gql.body["errors"]), "ingressFrontends[0].appName", name)
		require.Equal(t, before, e.left(), name)
	}

	// A wrong enforcement is refused also on an item that names no address. The GraphQL enum
	// takes no such value.
	wrong := item{"web", e.allowed, map[string]any{"port_enforcement": "prefered"}}
	r := e.post("user", "/v2/sessions", e.body("refused", rest([]item{wrong})))
	wantStatus(t, "a wrong enforcement", r, http.StatusBadRequest)
	require.Contains(t, e.text(r.body), "is not a port enforcement")
	require.Equal(t, before, e.left())
}

// A role with the create of sessions and none of ingresses opens no address, and keeps a group.
func TestServerNeedsTheIngressCreateToOpenAnIngressOfASession(t *testing.T) {
	t.Parallel()
	e := newSessionFrontendEnv(t)
	before := e.left()
	for name, more := range map[string]map[string]any{"a name": {"subdomain": "mine"}, "a port": {"port": 8443}} {
		body := map[string]any{"app_name": "ttyd", "ingress_gateway_group_id": e.allowed}
		input := map[string]any{"appName": "ttyd", "ingressGatewayGroupId": e.allowed}
		for k, v := range more {
			body[k], input[k] = v, v
		}
		r := e.post("user", "/v2/sessions", e.body("refused", []any{body}))
		wantStatus(t, name, r, http.StatusForbidden)
		gql := e.gql(createSessionMutation, map[string]any{"input": e.input("refused", []any{input})})
		require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], name)
		require.Equal(t, before, e.left(), name)
	}
	e.restCreated(e.body("group", []any{map[string]any{"app_name": "ttyd", "ingress_gateway_group_id": e.allowed}}))
}
