package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// ingressGatewayAuth is bearerAuth with a monitor.
type ingressGatewayAuth struct {
	bearerAuth
	monitor entity.UserID
}

func (a ingressGatewayAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if r.Header.Get("Authorization") == "Bearer monitor" {
		return requestctx.ActorUser{ID: a.monitor, Role: rbac.Monitor}, nil
	}
	return a.bearerAuth.Authenticate(r)
}

const (
	ingressGatewayClusterAddress = "https://kube-ingress-gateway-secret.example.com:6443"
	ingressGatewayClusterToken   = "ingress-gateway-cluster-token"
)

// ingressGatewayCluster writes a kubernetes execution environment with its token credential.
func ingressGatewayCluster(t *testing.T, pool *pgxpool.Pool, name string) string {
	t.Helper()
	var credential, id uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO credentials (name, type, secret) VALUES ($1, 'token', $2) RETURNING id`,
		name, ingressGatewayClusterToken).Scan(&credential))
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, api_address, credential_id, namespace)
		VALUES ($1, 'kubernetes', $2, $3, 'backend-ai') RETURNING id`, name, ingressGatewayClusterAddress, credential).Scan(&id))
	return id.String()
}

const ingressGatewayFields = `id entityId ingressGatewayGroupId executionEnvironmentId kind settings gateway { namespace name } createdAt updatedAt`

func TestServerServesIngressGateways(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	auth := ingressGatewayAuth{
		bearerAuth: bearerAuth{admin: seed.NewUser(t, pool, seed.User{Domain: domain}), user: seed.NewUser(t, pool, seed.User{Domain: domain})},
		monitor:    seed.NewUser(t, pool, seed.User{Domain: domain}),
	}
	base := startedServerAs(t, pool, auth) + app.APIPrefix

	var fake string
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind) VALUES ('ingress-gateway-fake', 'fake') RETURNING id::text`).Scan(&fake))
	first, second := ingressGatewayCluster(t, pool, "ingress-gateway-first"), ingressGatewayCluster(t, pool, "ingress-gateway-second")

	text := func(v any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	// bodies keeps every answer, to check that none names the cluster address or token.
	var bodies []string
	keep := func(r reply) reply {
		bodies = append(bodies, text(r.body))
		return r
	}
	post := func(token string, body map[string]any) reply {
		return keep(as(t, token).do(http.MethodPost, base+"/v2/ingress-gateways", text(body)))
	}
	get := func(token, id string) reply {
		return keep(as(t, token).do(http.MethodGet, base+"/v2/ingress-gateways/"+id, ""))
	}
	gqlDo := func(token, query string, variables map[string]any) reply {
		return keep(as(t, token).do(http.MethodPost, base+"/admin/gql", text(map[string]any{"query": query, "variables": variables})))
	}
	const createMutation = `mutation($input: CreateIngressGatewayInput!) { adminCreateIngressGateway(input: $input) { ` + ingressGatewayFields + ` } }`
	gqlCreate := func(token string, input map[string]any) reply {
		return gqlDo(token, createMutation, map[string]any{"input": input})
	}
	gqlGet := func(token, id string) reply {
		return gqlDo(token, `query($id: UUID!) { ingressGateway(id: $id) { `+ingressGatewayFields+` } }`, map[string]any{"id": id})
	}
	data := func(r reply, field string) map[string]any {
		t.Helper()
		require.Nil(t, r.body["errors"], "%v", r.body)
		return r.body["data"].(map[string]any)[field].(map[string]any)
	}
	wantCode := func(step string, r reply, code string) {
		t.Helper()
		wantStatus(t, step, r, http.StatusOK)
		errs, ok := r.body["errors"].([]any)
		require.True(t, ok, "%s: %v", step, r.body)
		require.Equal(t, code, errs[0].(map[string]any)["extensions"].(map[string]any)["code"], "%s: %v", step, r.body)
	}
	group := func(name string) string {
		r := as(t, "admin").do(http.MethodPost, base+"/v2/ingress-gateway-groups", text(map[string]any{"name": name, "purpose": "public", "network": "external"}))
		wantStatus(t, "group "+name, r, http.StatusCreated)
		return r.body["id"].(string)
	}
	public, internal := group("ingress-gateway-public"), group("ingress-gateway-internal")

	rest := func(group, cluster, gateway string) map[string]any {
		return map[string]any{
			"ingress_gateway_group_id": group, "execution_environment_id": cluster, "kind": "kubernetes",
			"gateway": map[string]any{"namespace": "backend-ai", "name": gateway},
		}
	}
	gql := func(group, cluster, gateway string) map[string]any {
		return map[string]any{
			"ingressGatewayGroupId": group, "executionEnvironmentId": cluster, "kind": "kubernetes",
			"gateway": map[string]any{"namespace": "backend-ai", "name": gateway},
		}
	}

	// A create returns the given values, and a get reads them back. Left out, the settings are {}.
	created := post("admin", rest(public, first, "apps"))
	wantStatus(t, "REST create", created, http.StatusCreated)
	restID := created.body["id"].(string)
	read := get("admin", restID)
	wantStatus(t, "REST get", read, http.StatusOK)
	require.Equal(t, created.body, read.body)
	for field, want := range map[string]any{
		"ingress_gateway_group_id": public, "execution_environment_id": first, "kind": "kubernetes", "settings": map[string]any{},
		"gateway": map[string]any{"namespace": "backend-ai", "name": "apps"},
	} {
		require.Equal(t, want, read.body[field], field)
	}

	input := gql(internal, first, "apps.internal")
	input["settings"] = map[string]any{}
	byGQL := data(gqlCreate("admin", input), "adminCreateIngressGateway")
	gqlID := byGQL["entityId"].(string)
	require.Equal(t, byGQL, data(gqlGet("admin", gqlID), "ingressGateway"))
	for field, want := range map[string]any{
		"ingressGatewayGroupId": internal, "executionEnvironmentId": first, "kind": "kubernetes", "settings": map[string]any{},
		"gateway": map[string]any{"namespace": "backend-ai", "name": "apps.internal"},
	} {
		require.Equal(t, want, byGQL[field], field)
	}

	// The relations and the node of the ingress gateway.
	related := data(gqlDo("admin", `query($id: UUID!) { ingressGateway(id: $id) { ingressGatewayGroup { name } executionEnvironment { name } } }`,
		map[string]any{"id": gqlID}), "ingressGateway")
	require.Equal(t, map[string]any{"name": "ingress-gateway-internal"}, related["ingressGatewayGroup"])
	require.Equal(t, map[string]any{"name": "ingress-gateway-first"}, related["executionEnvironment"])
	require.Equal(t, compat.EncodeRelayID("IngressGateway", uuid.MustParse(gqlID)), byGQL["id"])
	const nodeQuery = `query($id: ID!) { node(id: $id) { ... on IngressGateway { entityId } } }`
	require.Equal(t, gqlID, data(gqlDo("admin", nodeQuery, map[string]any{"id": byGQL["id"]}), "node")["entityId"])
	hidden := gqlDo("user", nodeQuery, map[string]any{"id": byGQL["id"]})
	require.Nil(t, hidden.body["data"].(map[string]any)["node"], "%v", hidden.body)

	// The same Gateway name in another cluster is another Gateway.
	wantStatus(t, "REST same Gateway name elsewhere", post("admin", rest(public, second, "apps")), http.StatusCreated)
	data(gqlCreate("admin", gql(internal, second, "apps.internal")), "adminCreateIngressGateway")

	// A second ingress gateway of the group in the cluster, also the same create again, and a Gateway in use are conflicts.
	other := group("ingress-gateway-other")
	wantStatus(t, "REST create twice", post("admin", rest(public, first, "apps")), http.StatusConflict)
	wantStatus(t, "REST second of the group", post("admin", rest(public, first, "more")), http.StatusConflict)
	wantStatus(t, "REST Gateway in use", post("admin", rest(other, first, "apps")), http.StatusConflict)
	wantCode("GraphQL create twice", gqlCreate("admin", gql(internal, first, "apps.internal")), "ingress-gateway_create_conflict")
	wantCode("GraphQL second of the group", gqlCreate("admin", gql(internal, first, "more")), "ingress-gateway_create_conflict")
	wantCode("GraphQL Gateway in use", gqlCreate("admin", gql(other, first, "apps")), "ingress-gateway_create_conflict")

	// A superadmin writes; a monitor reads; another user does neither.
	wantStatus(t, "REST create by a user", post("user", rest(other, first, "u")), http.StatusForbidden)
	wantStatus(t, "REST create by a monitor", post("monitor", rest(other, first, "m")), http.StatusForbidden)
	wantCode("GraphQL create by a user", gqlCreate("user", gql(other, first, "u")), "ingress-gateway_create_forbidden")
	wantCode("GraphQL create by a monitor", gqlCreate("monitor", gql(other, first, "m")), "ingress-gateway_create_forbidden")
	wantStatus(t, "REST get by a user", get("user", restID), http.StatusForbidden)
	wantCode("GraphQL get by a user", gqlGet("user", restID), "ingress-gateway_read_forbidden")
	wantStatus(t, "REST get by a monitor", get("monitor", restID), http.StatusOK)
	require.Equal(t, gqlID, data(gqlGet("monitor", gqlID), "ingressGateway")["entityId"])

	missing := uuid.Must(uuid.NewV7()).String()
	wantStatus(t, "REST get of a missing ingress gateway", get("admin", missing), http.StatusNotFound)
	wantCode("GraphQL get of a missing ingress gateway", gqlGet("admin", missing), "ingress-gateway_read_not-found")

	// Every refused input is a bad request.
	const invalid, unvalidated, unparsed = "ingress-gateway_create_bad-request", "request_validate_bad-request", "request_parse_bad-request"
	// The entity extension registry refuses a kind and its settings with its own domain.
	const extension = "entityext_create_bad-request"
	label := strings.Repeat("a", 63)
	for _, bad := range []struct {
		name string
		// field and value replace one value of a valid input; a nil value leaves the field out.
		field string
		value any
		code  string
	}{
		{"missing ingress gateway group", "ingress_gateway_group_id", missing, invalid},
		{"missing execution environment", "execution_environment_id", missing, invalid},
		{"not a kubernetes environment", "execution_environment_id", fake, invalid},
		{"another namespace", "gateway", map[string]any{"namespace": "default", "name": "bad"}, invalid},
		{"no Gateway", "gateway", nil, invalid},
		{"no kind", "kind", nil, unparsed},
		{"empty kind", "kind", "", unvalidated},
		{"unknown kind", "kind", "nginx", extension},
		{"kind too long", "kind", strings.Repeat("a", 65), unvalidated},
		{"unknown setting", "settings", map[string]any{"class": "x"}, extension},
		{"settings not an object", "settings", []int{1}, extension},
		{"empty namespace", "gateway", map[string]any{"namespace": "", "name": "bad"}, unvalidated},
		{"namespace too long", "gateway", map[string]any{"namespace": label + "a", "name": "bad"}, unvalidated},
		{"namespace format", "gateway", map[string]any{"namespace": "Backend_AI", "name": "bad"}, invalid},
		{"empty name", "gateway", map[string]any{"namespace": "backend-ai", "name": ""}, unvalidated},
		{"name too long", "gateway", map[string]any{"namespace": "backend-ai", "name": strings.Repeat("a.", 127)}, unvalidated},
		{"label too long", "gateway", map[string]any{"namespace": "backend-ai", "name": label + "a"}, invalid},
		{"name format", "gateway", map[string]any{"namespace": "backend-ai", "name": "Bad_Name"}, invalid},
		{"NUL in the name", "gateway", map[string]any{"namespace": "backend-ai", "name": "a\x00b"}, invalid},
	} {
		camel := map[string]string{"ingress_gateway_group_id": "ingressGatewayGroupId", "execution_environment_id": "executionEnvironmentId"}
		field, ok := camel[bad.field]
		if !ok {
			field = bad.field
		}
		body, variables := rest(other, first, "bad"), gql(other, first, "bad")
		if bad.value == nil {
			delete(body, bad.field)
			delete(variables, field)
		} else {
			body[bad.field], variables[field] = bad.value, bad.value
		}
		wantStatus(t, "REST "+bad.name, post("admin", body), http.StatusBadRequest)

		r := gqlCreate("admin", variables)
		require.Less(t, r.status, http.StatusInternalServerError, "GraphQL %s: %v", bad.name, r.body)
		errs, ok := r.body["errors"].([]any)
		require.True(t, ok, "GraphQL %s: %v", bad.name, r.body)
		require.Equal(t, bad.code, errs[0].(map[string]any)["extensions"].(map[string]any)["code"], "GraphQL %s: %v", bad.name, r.body)
	}

	var count int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_gateways`).Scan(&count))
	require.Equal(t, 4, count)

	// The creates are audited, and no answer or audit entry names the address or the token.
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'create_ingress_gateway' AND status = 'success'`).Scan(&count))
	require.Equal(t, 4, count)
	var audit string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT string_agg(row_to_json(a)::text, '') FROM audit_logs a`).Scan(&audit))
	for _, got := range append(bodies, audit) {
		require.NotContains(t, got, "kube-ingress-gateway-secret")
		require.NotContains(t, got, ingressGatewayClusterToken)
	}
}
