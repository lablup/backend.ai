package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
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

// ingressGatewayGroupUse lets project use the group. The API that writes the relation does not exist
// yet, so the test writes it as a relation of the row package.
type ingressGatewayGroupUse struct {
	group   uuid.UUID
	project entity.ProjectID
}

func (u ingressGatewayGroupUse) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	_, err := tx.Exec(ctx, `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES ($1, 'project', $2)`,
		u.group, u.project.UUID())
	return err == nil, err
}

func (u ingressGatewayGroupUse) Pair() row.Pair {
	return row.Pair{Scope: u.project.Runtime(), Target: entity.RuntimeID{Type: ingressgatewaygroup.Type(), UUID: u.group}}
}

func (ingressGatewayGroupUse) Preconditions() []row.Precondition { return nil }

const ingressGatewayGroupFields = `id entityId name purpose network wildcardDomain httpsPorts tcpPorts allowedClientIps isDefault createdAt updatedAt`

func TestServerServesIngressGatewayGroups(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member},
		Grants: []seed.Grant{{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead}}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix

	text := func(v any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	post := func(token string, body map[string]any) reply {
		return as(t, token).do(http.MethodPost, base+"/v2/ingress-gateway-groups", text(body))
	}
	get := func(token, id string) reply {
		return as(t, token).do(http.MethodGet, base+"/v2/ingress-gateway-groups/"+id, "")
	}
	gqlDo := func(token, query string, variables map[string]any) reply {
		r := as(t, token).do(http.MethodPost, base+"/admin/gql", text(map[string]any{"query": query, "variables": variables}))
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	const createMutation = `mutation($input: CreateIngressGatewayGroupInput!) { adminCreateIngressGatewayGroup(input: $input) { ` + ingressGatewayGroupFields + ` } }`
	const getQuery = `query($id: UUID!) { ingressGatewayGroup(id: $id) { ` + ingressGatewayGroupFields + ` } }`
	const nodeQuery = `query($id: ID!) { node(id: $id) { ... on IngressGatewayGroup { name } } }`
	gqlCreate := func(token string, input map[string]any) reply {
		return gqlDo(token, createMutation, map[string]any{"input": input})
	}
	gqlGet := func(token, id string) reply { return gqlDo(token, getQuery, map[string]any{"id": id}) }
	data := func(r reply, field string) map[string]any {
		t.Helper()
		require.Nil(t, r.body["errors"], "%v", r.body)
		return r.body["data"].(map[string]any)[field].(map[string]any)
	}
	wantCode := func(step string, r reply, code string) {
		t.Helper()
		errs, ok := r.body["errors"].([]any)
		require.True(t, ok, "%s: %v", step, r.body)
		require.Equal(t, code, errs[0].(map[string]any)["extensions"].(map[string]any)["code"], "%s: %v", step, r.body)
	}

	// A create returns the given values, and a get reads them back.
	created := post("admin", map[string]any{
		"name": "rest", "purpose": "authenticated", "network": "internal", "wildcard_domain": "rest.example.com",
		"https_ports": []int{443, 8443}, "tcp_ports": []int{30000},
		"allowed_client_ips": []string{"10.0.0.0/8", "192.0.2.7"}, "is_default": true,
	})
	wantStatus(t, "REST create", created, http.StatusCreated)
	restID := created.body["id"].(string)
	read := get("admin", restID)
	wantStatus(t, "REST get", read, http.StatusOK)
	require.Equal(t, created.body, read.body)
	for field, want := range map[string]any{
		"name": "rest", "purpose": "authenticated", "network": "internal", "wildcard_domain": "rest.example.com",
		"https_ports": []any{443.0, 8443.0}, "tcp_ports": []any{30000.0},
		"allowed_client_ips": []any{"10.0.0.0/8", "192.0.2.7/32"}, "is_default": true,
	} {
		require.Equal(t, want, read.body[field], field)
	}

	byGQL := data(gqlCreate("admin", map[string]any{
		"name": "gql", "purpose": "PUBLIC", "network": "EXTERNAL", "wildcardDomain": "gql.example.com",
		"httpsPorts": []int{9443}, "tcpPorts": []int{30001}, "allowedClientIps": []string{"2001:db8::/32"}, "isDefault": true,
	}), "adminCreateIngressGatewayGroup")
	gqlID := byGQL["entityId"].(string)
	require.Equal(t, byGQL, data(gqlGet("admin", gqlID), "ingressGatewayGroup"))
	for field, want := range map[string]any{
		"name": "gql", "purpose": "PUBLIC", "network": "EXTERNAL", "wildcardDomain": "gql.example.com",
		"httpsPorts": []any{9443.0}, "tcpPorts": []any{30001.0}, "allowedClientIps": []any{"2001:db8::/32"}, "isDefault": true,
	} {
		require.Equal(t, want, byGQL[field], field)
	}
	plain := data(gqlCreate("admin", map[string]any{"name": "plain", "purpose": "PUBLIC", "network": "EXTERNAL"}), "adminCreateIngressGatewayGroup")
	require.Nil(t, plain["wildcardDomain"])
	require.Equal(t, []any{}, plain["httpsPorts"])
	require.Equal(t, []any{}, plain["tcpPorts"])
	require.Equal(t, []any{}, plain["allowedClientIps"])
	require.Equal(t, false, plain["isDefault"])

	// A new default of a purpose takes the mark from the previous one.
	next := post("admin", map[string]any{"name": "next", "purpose": "authenticated", "network": "external", "is_default": true})
	wantStatus(t, "REST create of the next default", next, http.StatusCreated)
	require.Equal(t, true, next.body["is_default"])
	require.Equal(t, false, get("admin", restID).body["is_default"])
	nextGQL := data(gqlCreate("admin", map[string]any{"name": "next-gql", "purpose": "PUBLIC", "network": "EXTERNAL", "isDefault": true}), "adminCreateIngressGatewayGroup")
	require.Equal(t, true, nextGQL["isDefault"])
	require.Equal(t, false, data(gqlGet("admin", gqlID), "ingressGatewayGroup")["isDefault"])

	// The domain of another group is a conflict.
	wantStatus(t, "REST taken domain", post("admin", map[string]any{
		"name": "taken", "purpose": "public", "network": "external", "wildcard_domain": "gql.example.com",
	}), http.StatusConflict)
	wantCode("GraphQL taken domain", gqlCreate("admin", map[string]any{
		"name": "taken", "purpose": "PUBLIC", "network": "EXTERNAL", "wildcardDomain": "rest.example.com",
	}), "ingress-gateway-group_create_conflict")

	// A create by another user is forbidden, also by one who reads ingress gateway groups.
	wantStatus(t, "REST create by a user", post("user", map[string]any{"name": "u", "purpose": "public", "network": "external"}), http.StatusForbidden)
	wantCode("GraphQL create by a user", gqlCreate("user", map[string]any{"name": "u", "purpose": "PUBLIC", "network": "EXTERNAL"}), "ingress-gateway-group_create_forbidden")

	// A user reads the groups a project of theirs may use.
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGatewayGroupUse{group: uuid.MustParse(restID), project: project})
		return err
	}))
	wantStatus(t, "REST get of an allowed group", get("user", restID), http.StatusOK)
	require.Equal(t, "rest", data(gqlGet("user", restID), "ingressGatewayGroup")["name"])
	wantStatus(t, "REST get of another group", get("user", gqlID), http.StatusForbidden)
	wantCode("GraphQL get of another group", gqlGet("user", gqlID), "ingress-gateway-group_read_forbidden")
	relayID := byGQL["id"].(string)
	require.Equal(t, compat.EncodeRelayID("IngressGatewayGroup", uuid.MustParse(gqlID)), relayID)
	node := gqlDo("user", nodeQuery, map[string]any{"id": relayID})
	require.Nil(t, node.body["data"].(map[string]any)["node"], "%v", node.body)
	require.Equal(t, "gql", data(gqlDo("admin", nodeQuery, map[string]any{"id": relayID}), "node")["name"])

	missing := uuid.Must(uuid.NewV7()).String()
	wantStatus(t, "REST get of a missing group", get("admin", missing), http.StatusNotFound)
	wantCode("GraphQL get of a missing group", gqlGet("admin", missing), "ingress-gateway-group_read_not-found")

	// A bad port, client network or other value is a bad request, never a server error.
	for _, bad := range []struct {
		name  string
		field string
		value any
	}{
		{"port 0", "https_ports", []int{0}},
		{"port over 65535", "tcp_ports", []int{65536}},
		{"port over 32 bits", "tcp_ports", []int64{1<<32 + 80}},
		{"port that is not a number", "https_ports", []string{"web"}},
		{"port named twice", "https_ports", []int{80, 80}},
		{"tcp 443", "tcp_ports", []int{443}},
		{"not a network", "allowed_client_ips", []string{"anywhere"}},
		{"host bits", "allowed_client_ips", []string{"10.0.0.1/8"}},
		{"prefix too long", "allowed_client_ips", []string{"10.0.0.0/33"}},
		{"zone", "allowed_client_ips", []string{"fe80::1%eth0"}},
		{"network named twice", "allowed_client_ips", []string{"10.0.0.0/8", "10.0.0.0/8"}},
		{"wildcard", "wildcard_domain", "*.example.com"},
		{"empty name", "name", ""},
		{"NUL in the name", "name", "a\x00b"},
		{"purpose", "purpose", "open"},
		{"network", "network", "lan"},
	} {
		body := map[string]any{"name": "bad", "purpose": "public", "network": "external"}
		body[bad.field] = bad.value
		wantStatus(t, "REST "+bad.name, post("admin", body), http.StatusBadRequest)

		input := map[string]any{"name": "bad", "purpose": "PUBLIC", "network": "EXTERNAL"}
		camel := map[string]string{"https_ports": "httpsPorts", "tcp_ports": "tcpPorts", "allowed_client_ips": "allowedClientIps", "wildcard_domain": "wildcardDomain"}
		field, ok := camel[bad.field]
		if !ok {
			field = bad.field
		}
		input[field] = bad.value
		r := as(t, "admin").do(http.MethodPost, base+"/admin/gql", text(map[string]any{"query": createMutation, "variables": map[string]any{"input": input}}))
		require.Less(t, r.status, http.StatusInternalServerError, "GraphQL %s: %v", bad.name, r.body)
		errs, ok := r.body["errors"].([]any)
		require.True(t, ok, "GraphQL %s: %v", bad.name, r.body)
		code, _ := errs[0].(map[string]any)["extensions"].(map[string]any)["code"].(string)
		// A value of the wrong type is refused while the request is parsed.
		refused := []string{"ingress-gateway-group_create_bad-request", "request_validate_bad-request", "request_parse_bad-request"}
		require.True(t, slices.Contains(refused, code), "GraphQL %s: %v", bad.name, r.body)
	}
	var count int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_gateway_groups WHERE name IN ('bad', 'taken', 'u')`).Scan(&count))
	require.Zero(t, count)
}
