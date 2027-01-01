package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ingressGatewayGroupAPI sends the update and the purge of an ingress gateway group to both APIs.
type ingressGatewayGroupAPI struct {
	t    *testing.T
	base string
	pool *pgxpool.Pool
}

func (a ingressGatewayGroupAPI) text(v any) string {
	b, err := json.Marshal(v)
	require.NoError(a.t, err)
	return string(b)
}

func (a ingressGatewayGroupAPI) url(id string) string {
	return a.base + "/v2/ingress-gateway-groups/" + id
}

func (a ingressGatewayGroupAPI) get(id string) map[string]any {
	a.t.Helper()
	r := as(a.t, "admin").do(http.MethodGet, a.url(id), "")
	wantStatus(a.t, "REST get", r, http.StatusOK)
	return r.body
}

func (a ingressGatewayGroupAPI) patch(token, id string, body any) reply {
	return as(a.t, token).do(http.MethodPatch, a.url(id), a.text(body))
}

func (a ingressGatewayGroupAPI) purge(token, id string) reply {
	return as(a.t, token).do(http.MethodPost, a.url(id)+"/purge", "")
}

func (a ingressGatewayGroupAPI) gql(token, query string, variables map[string]any) reply {
	r := as(a.t, token).do(http.MethodPost, a.base+"/admin/gql", a.text(map[string]any{"query": query, "variables": variables}))
	require.Less(a.t, r.status, http.StatusInternalServerError, "%v", r.body)
	return r
}

func (a ingressGatewayGroupAPI) gqlUpdate(token, id string, input map[string]any) reply {
	return a.gql(token, `mutation($id: UUID!, $input: UpdateIngressGatewayGroupInput!) { updateIngressGatewayGroup(id: $id, input: $input) { `+ingressGatewayGroupFields+` } }`,
		map[string]any{"id": id, "input": input})
}

func (a ingressGatewayGroupAPI) gqlPurge(token, id string) reply {
	return a.gql(token, `mutation($id: UUID!) { purgeIngressGatewayGroup(id: $id) { `+ingressGatewayGroupFields+` } }`, map[string]any{"id": id})
}

func (a ingressGatewayGroupAPI) data(r reply, field string) map[string]any {
	a.t.Helper()
	require.Nil(a.t, r.body["errors"], "%v", r.body)
	return r.body["data"].(map[string]any)[field].(map[string]any)
}

// refused is a request both APIs answer with the same error: the REST status and the code.
type refused struct {
	step   string
	rest   reply
	gql    reply
	status int
	code   string
}

func (a ingressGatewayGroupAPI) wantRefused(w refused) {
	a.t.Helper()
	wantStatus(a.t, "REST "+w.step, w.rest, w.status)
	require.Equal(a.t, w.code, w.rest.body["error_code"], "REST %s: %v", w.step, w.rest.body)
	errs, ok := w.gql.body["errors"].([]any)
	require.True(a.t, ok, "GraphQL %s: %v", w.step, w.gql.body)
	require.Equal(a.t, w.code, errs[0].(map[string]any)["extensions"].(map[string]any)["code"], "GraphQL %s: %v", w.step, w.gql.body)
}

// audited counts the audit entries of an action on a group with a status.
func (a ingressGatewayGroupAPI) audited(action, status, id string) int {
	a.t.Helper()
	var n int
	require.NoError(a.t, a.pool.QueryRow(a.t.Context(),
		`SELECT count(*) FROM audit_logs WHERE action_name = $1 AND status = $2 AND entity_id = $3`, action, status, id).Scan(&n))
	return n
}

func TestServerUpdatesAndPurgesIngressGatewayGroups(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member},
		Grants: []seed.Grant{{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead}}})
	a := ingressGatewayGroupAPI{t: t, pool: pool, base: startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix}
	rows := ingressFrontendRows{t: t, pool: pool}

	create := func(body map[string]any) string {
		r := as(t, "admin").do(http.MethodPost, a.base+"/v2/ingress-gateway-groups", a.text(body))
		wantStatus(t, "create", r, http.StatusCreated)
		return r.body["id"].(string)
	}
	group := func(name string, isDefault bool) string {
		return create(map[string]any{
			"name": name, "purpose": "public", "network": "external", "wildcard_domain": name + ".example.com",
			"https_ports": []int{443, 8443}, "tcp_ports": []int{30000, 30001}, "allowed_client_ips": []string{"10.0.0.0/8"}, "is_default": isDefault,
		})
	}
	restID, gqlID := group("rest", false), group("gql", false)
	other := create(map[string]any{"name": "other", "purpose": "public", "network": "external", "wildcard_domain": "other.example.com", "is_default": true})

	// An update changes the fields given, and a get reads them back.
	updated := a.patch("admin", restID, map[string]any{
		"name": "rest-2", "network": "internal", "wildcard_domain": "rest-2.example.com",
		"https_ports": []int{443, 9443}, "tcp_ports": []int{31000}, "allowed_client_ips": []string{"192.0.2.7"}, "is_default": true,
	})
	wantStatus(t, "REST update", updated, http.StatusOK)
	require.Equal(t, a.get(restID), updated.body)
	for field, want := range map[string]any{
		"name": "rest-2", "purpose": "public", "network": "internal", "wildcard_domain": "rest-2.example.com",
		"https_ports": []any{443.0, 9443.0}, "tcp_ports": []any{31000.0}, "allowed_client_ips": []any{"192.0.2.7/32"}, "is_default": true,
	} {
		require.Equal(t, want, updated.body[field], field)
	}
	require.Equal(t, false, a.get(other)["is_default"], "the previous default")
	byGQL := a.data(a.gqlUpdate("admin", gqlID, map[string]any{
		"name": "gql-2", "network": "INTERNAL", "wildcardDomain": "gql-2.example.com",
		"httpsPorts": []int{443, 9443}, "tcpPorts": []int{31000}, "allowedClientIps": []string{"192.0.2.7"}, "isDefault": true,
	}), "updateIngressGatewayGroup")
	for field, want := range map[string]any{
		"name": "gql-2", "purpose": "PUBLIC", "network": "INTERNAL", "wildcardDomain": "gql-2.example.com",
		"httpsPorts": []any{443.0, 9443.0}, "tcpPorts": []any{31000.0}, "allowedClientIps": []any{"192.0.2.7/32"}, "isDefault": true,
	} {
		require.Equal(t, want, byGQL[field], field)
	}
	require.Equal(t, false, a.get(restID)["is_default"], "the previous default")
	require.Positive(t, a.audited("update_ingress_gateway_group", "success", restID))
	require.Positive(t, a.audited("update_ingress_gateway_group", "success", gqlID))

	// An empty input changes nothing, and a field left out stays.
	before := a.get(restID)
	empty := a.patch("admin", restID, map[string]any{})
	wantStatus(t, "REST empty update", empty, http.StatusOK)
	require.Equal(t, before, empty.body)
	beforeGQL := a.get(gqlID)
	require.Equal(t, "gql-2", a.data(a.gqlUpdate("admin", gqlID, map[string]any{}), "updateIngressGatewayGroup")["name"])
	require.Equal(t, beforeGQL, a.get(gqlID))

	// A null domain and an empty list clear the value.
	cleared := a.patch("admin", restID, map[string]any{"wildcard_domain": nil, "https_ports": []int{}, "tcp_ports": []int{}, "allowed_client_ips": []string{}})
	wantStatus(t, "REST clear", cleared, http.StatusOK)
	clearedGQL := a.data(a.gqlUpdate("admin", gqlID, map[string]any{"wildcardDomain": nil, "httpsPorts": []int{}, "tcpPorts": []int{}, "allowedClientIps": []string{}}), "updateIngressGatewayGroup")
	for field, names := range map[string][2]string{
		"https_ports": {"httpsPorts", "[]"}, "tcp_ports": {"tcpPorts", "[]"}, "allowed_client_ips": {"allowedClientIps", "[]"},
		"wildcard_domain": {"wildcardDomain", "null"},
	} {
		require.Equal(t, names[1], a.text(cleared.body[field]), field)
		require.Equal(t, names[1], a.text(clearedGQL[names[0]]), names[0])
	}
	require.Equal(t, "rest-2", cleared.body["name"])
	require.Equal(t, "gql-2", clearedGQL["name"])

	// The purpose does not change: naming it is a bad request and nothing is written.
	for _, purpose := range []any{"authenticated", "public", nil} {
		a.wantRefused(refused{step: "purpose", status: http.StatusBadRequest, code: "request_parse_bad-request",
			rest: a.patch("admin", restID, map[string]any{"purpose": purpose, "name": "changed"}),
			gql:  a.gqlUpdate("admin", restID, map[string]any{"purpose": "AUTHENTICATED", "name": "changed"})})
	}
	wantStatus(t, "REST purpose in another case", a.patch("admin", restID, map[string]any{"Purpose": "authenticated"}), http.StatusBadRequest)
	require.Equal(t, "rest-2", a.get(restID)["name"])
	require.Equal(t, "public", a.get(restID)["purpose"])

	// A bad value is a bad request.
	for field, bad := range map[string]struct {
		name  string
		value any
	}{
		"name":               {"name", ""},
		"wildcard_domain":    {"wildcardDomain", "*.example.com"},
		"https_ports":        {"httpsPorts", []int{0}},
		"tcp_ports":          {"tcpPorts", []int{443}},
		"allowed_client_ips": {"allowedClientIps", []string{"10.0.0.1/8"}},
	} {
		wantStatus(t, "REST bad "+field, a.patch("admin", restID, map[string]any{field: bad.value}), http.StatusBadRequest)
		errs, ok := a.gqlUpdate("admin", restID, map[string]any{bad.name: bad.value}).body["errors"].([]any)
		require.True(t, ok, "GraphQL bad %s", field)
		require.Contains(t, errs[0].(map[string]any)["extensions"].(map[string]any)["code"], "bad-request", field)
	}

	// The name and the domain of another group are conflicts, and the default stays one.
	for _, c := range []struct {
		step, rest, gql string
		value           any
	}{
		{"taken name", "name", "name", "other"},
		{"taken domain", "wildcard_domain", "wildcardDomain", "other.example.com"},
		{"unset default", "is_default", "isDefault", false},
	} {
		// gql is the default after the update above.
		a.wantRefused(refused{step: c.step, status: http.StatusConflict, code: "ingress-gateway-group_update_conflict",
			rest: a.patch("admin", gqlID, map[string]any{c.rest: c.value}),
			gql:  a.gqlUpdate("admin", gqlID, map[string]any{c.gql: c.value})})
	}

	// A frontend holds its port, needs the client networks on a TCP port, becomes pending on a
	// changed domain and keeps the group.
	held := group("held", false)
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGatewayGroupUse{group: uuid.MustParse(held), project: project})
		return err
	}))
	session := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	rows.provision(session, project)
	appName := "vnc"
	frontend := rows.add(ingressFrontendRow{target: session, app: &appName, group: uuid.MustParse(held), subdomain: "vnc", listen: 30000, state: "applied"})
	for _, c := range []struct {
		step, rest, gql string
		value           any
	}{
		{"used port", "tcp_ports", "tcpPorts", []int{30001}},
		{"empty client networks", "allowed_client_ips", "allowedClientIps", []string{}},
	} {
		a.wantRefused(refused{step: c.step, status: http.StatusConflict, code: "ingress-gateway-group_update_conflict",
			rest: a.patch("admin", held, map[string]any{c.rest: c.value}),
			gql:  a.gqlUpdate("admin", held, map[string]any{c.gql: c.value})})
	}
	state := func() string {
		var s string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT state FROM ingress_frontends WHERE id = $1`, frontend).Scan(&s))
		return s
	}
	apply := func() {
		_, err := pool.Exec(t.Context(), `UPDATE ingress_frontends SET state = 'applied' WHERE id = $1`, frontend)
		require.NoError(t, err)
	}
	wantStatus(t, "REST domain change", a.patch("admin", held, map[string]any{"wildcard_domain": "moved.example.com"}), http.StatusOK)
	require.Equal(t, "pending", state())
	apply()
	a.data(a.gqlUpdate("admin", held, map[string]any{"wildcardDomain": "moved-2.example.com"}), "updateIngressGatewayGroup")
	require.Equal(t, "pending", state())

	// Only a superadmin updates and purges, also not one who reads the group.
	wantStatus(t, "REST get by a user", as(t, "user").do(http.MethodGet, a.url(held), ""), http.StatusOK)
	a.wantRefused(refused{step: "update by a user", status: http.StatusForbidden, code: "ingress-gateway-group_update_forbidden",
		rest: a.patch("user", held, map[string]any{"name": "mine"}), gql: a.gqlUpdate("user", held, map[string]any{"name": "mine"})})
	a.wantRefused(refused{step: "purge by a user", status: http.StatusForbidden, code: "ingress-gateway-group_purge_forbidden",
		rest: a.purge("user", held), gql: a.gqlPurge("user", held)})
	require.Equal(t, "held", a.get(held)["name"])
	require.Positive(t, a.audited("update_ingress_gateway_group", "denied", held))
	require.Positive(t, a.audited("purge_ingress_gateway_group", "denied", held))

	missing := uuid.Must(uuid.NewV7()).String()
	a.wantRefused(refused{step: "update of a missing group", status: http.StatusNotFound, code: "ingress-gateway-group_update_not-found",
		rest: a.patch("admin", missing, map[string]any{"name": "x"}), gql: a.gqlUpdate("admin", missing, map[string]any{"name": "x"})})
	a.wantRefused(refused{step: "purge of a missing group", status: http.StatusNotFound, code: "ingress-gateway-group_purge_not-found",
		rest: a.purge("admin", missing), gql: a.gqlPurge("admin", missing)})

	// A default group and one with a frontend are kept.
	for step, id := range map[string]string{"default group": gqlID, "group with a frontend": held} {
		a.wantRefused(refused{step: "purge of a " + step, status: http.StatusConflict, code: "ingress-gateway-group_purge_conflict",
			rest: a.purge("admin", id), gql: a.gqlPurge("admin", id)})
		require.NotEmpty(t, a.get(id)["name"])
	}

	// A group that is neither is deleted, and answered as it was.
	was := a.get(restID)
	purged := a.purge("admin", restID)
	wantStatus(t, "REST purge", purged, http.StatusOK)
	require.Equal(t, was, purged.body)
	require.Equal(t, "other", a.data(a.gqlPurge("admin", other), "purgeIngressGatewayGroup")["name"])
	for _, id := range []string{restID, other} {
		wantStatus(t, "REST get of a purged group", as(t, "admin").do(http.MethodGet, a.url(id), ""), http.StatusNotFound)
		require.Positive(t, a.audited("purge_ingress_gateway_group", "success", id))
	}
}
