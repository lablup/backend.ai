package app_test

import (
	"encoding/json"
	"fmt"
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
	"github.com/lablup/backend.ai/internal/manager/app"
)

// ingressFrontendOf is a frontend of a new deployment in the cluster.
type ingressFrontendOf struct {
	group, cluster string
	domain         entity.DomainID
	user           entity.UserID
	index          int
}

// ingressFrontend writes the frontend: the API that makes one does not exist yet.
func ingressFrontend(t *testing.T, pool *pgxpool.Pool, f ingressFrontendOf) {
	t.Helper()
	project := seed.NewProject(t, pool, seed.Project{Domain: f.domain})
	var resourceGroup uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id)
		INSERT INTO resource_groups (name, execution_environment_id, scheduling_profile_id) SELECT $1, $2, p.id FROM p RETURNING id`,
		fmt.Sprintf("ingress-gateway-rg-%d", f.index), f.cluster).Scan(&resourceGroup))
	id, deployment, backend := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	name := fmt.Sprintf("app-%d", f.index)
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO deployments (id, name, domain_id, project_id, owner_id, resource_group_id, replica_count, desired_replica_count, desired_state, state, state_changed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, 1, 'ready', 'ready', now(), now())`, []any{deployment, name, f.domain.UUID(), project.UUID(), f.user.UUID(), resourceGroup}},
			{`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('deployment', $1)`, []any{deployment}},
			{`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $2) RETURNING id, entity_type, entity_id)
				INSERT INTO ingress_backends (id, entity_type, entity_id, ingress_id) SELECT $1::uuid, entity_type, entity_id, id FROM i`, []any{backend, deployment}},
			{`INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port) VALUES ($1, (SELECT ingress_id FROM ingress_backends WHERE id = $2), $3, $4, 443)`,
				[]any{id, backend, f.group, name}},
			{`INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) VALUES ($1, $2, $3)`, []any{f.group, name, id}},
			{`INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) VALUES ($1, 443, $2)`, []any{f.group, id}},
		} {
			if _, err := tx.Exec(t.Context(), s.sql, s.args...); err != nil {
				return err
			}
		}
		return nil
	}))
}

func TestServerServesIngressGatewayUpdatesAndPurges(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	auth := ingressGatewayAuth{
		bearerAuth: bearerAuth{admin: seed.NewUser(t, pool, seed.User{Domain: domain}), user: seed.NewUser(t, pool, seed.User{Domain: domain})},
		monitor:    seed.NewUser(t, pool, seed.User{Domain: domain}),
	}
	base := startedServerAs(t, pool, auth) + app.APIPrefix
	first, second := ingressGatewayCluster(t, pool, "ingress-gateway-first"), ingressGatewayCluster(t, pool, "ingress-gateway-second")

	text := func(v any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	send := func(token, method, path, body string) reply {
		return as(t, token).do(method, base+path, body)
	}
	gqlDo := func(token, query string, variables map[string]any) reply {
		r := send(token, http.MethodPost, "/admin/gql", text(map[string]any{"query": query, "variables": variables}))
		require.Less(t, r.status, http.StatusInternalServerError, "%v", r.body)
		return r
	}
	patch := func(token, id string, body map[string]any) reply {
		return send(token, http.MethodPatch, "/v2/ingress-gateways/"+id, text(body))
	}
	purge := func(token, id string) reply {
		return send(token, http.MethodPost, "/v2/ingress-gateways/"+id+"/purge", "")
	}
	gqlUpdate := func(token, id string, input map[string]any) reply {
		return gqlDo(token, `mutation($id: UUID!, $input: UpdateIngressGatewayInput!) { updateIngressGateway(id: $id, input: $input) { `+ingressGatewayFields+` } }`,
			map[string]any{"id": id, "input": input})
	}
	gqlPurge := func(token, id string) reply {
		return gqlDo(token, `mutation($id: UUID!) { purgeIngressGateway(id: $id) { `+ingressGatewayFields+` } }`, map[string]any{"id": id})
	}
	data := func(r reply, field string) map[string]any {
		t.Helper()
		require.Nil(t, r.body["errors"], "%v", r.body)
		return r.body["data"].(map[string]any)[field].(map[string]any)
	}
	// refused checks that both APIs answer with the REST status and the code.
	refused := func(step string, rest, gql reply, status int, code string) {
		t.Helper()
		wantStatus(t, "REST "+step, rest, status)
		require.Equal(t, code, rest.body["error_code"], "REST %s: %v", step, rest.body)
		errs, ok := gql.body["errors"].([]any)
		require.True(t, ok, "GraphQL %s: %v", step, gql.body)
		require.Equal(t, code, errs[0].(map[string]any)["extensions"].(map[string]any)["code"], "GraphQL %s: %v", step, gql.body)
	}

	r := send("admin", http.MethodPost, "/v2/ingress-gateway-groups", text(map[string]any{"name": "ingress-gateway-web", "purpose": "public", "network": "external"}))
	wantStatus(t, "group", r, http.StatusCreated)
	group := r.body["id"].(string)
	create := func(cluster, gateway string) string {
		r := send("admin", http.MethodPost, "/v2/ingress-gateways", text(map[string]any{
			"ingress_gateway_group_id": group, "execution_environment_id": cluster, "kind": "kubernetes",
			"gateway": map[string]any{"namespace": "backend-ai", "name": gateway},
		}))
		wantStatus(t, "create", r, http.StatusCreated)
		return r.body["id"].(string)
	}
	restID, gqlID := create(first, "apps"), create(second, "apps")

	gateway := func(name string) map[string]any {
		return map[string]any{"gateway": map[string]any{"namespace": "backend-ai", "name": name}}
	}
	updated := patch("admin", restID, gateway("apps-2"))
	wantStatus(t, "REST update", updated, http.StatusOK)
	byGQL := data(gqlUpdate("admin", gqlID, gateway("apps-2")), "updateIngressGateway")
	require.Equal(t, updated.body["gateway"], byGQL["gateway"])
	require.Equal(t, map[string]any{"namespace": "backend-ai", "name": "apps-2"}, byGQL["gateway"])
	same := patch("admin", restID, map[string]any{})
	wantStatus(t, "REST empty update", same, http.StatusOK)
	require.Equal(t, updated.body, same.body)
	require.Equal(t, byGQL, data(gqlUpdate("admin", gqlID, map[string]any{}), "updateIngressGateway"))

	for _, token := range []string{"user", "monitor"} {
		refused("update by a "+token, patch(token, restID, gateway("x")), gqlUpdate(token, gqlID, gateway("x")),
			http.StatusForbidden, "ingress-gateway_update_forbidden")
		refused("purge by a "+token, purge(token, restID), gqlPurge(token, gqlID), http.StatusForbidden, "ingress-gateway_purge_forbidden")
	}
	missing := uuid.Must(uuid.NewV7()).String()
	refused("update of a missing ingress gateway", patch("admin", missing, gateway("x")), gqlUpdate("admin", missing, gateway("x")),
		http.StatusNotFound, "ingress-gateway_update_not-found")
	refused("purge of a missing ingress gateway", purge("admin", missing), gqlPurge("admin", missing), http.StatusNotFound, "ingress-gateway_purge_not-found")
	for rest, gql := range map[string]string{"ingress_gateway_group_id": "ingressGatewayGroupId", "execution_environment_id": "executionEnvironmentId"} {
		refused("update with "+rest, patch("admin", restID, map[string]any{rest: group}), gqlUpdate("admin", gqlID, map[string]any{gql: group}),
			http.StatusBadRequest, "request_parse_bad-request")
	}

	// A frontend of the group on a deployment of each cluster holds both ingress gateways.
	for i, cluster := range []string{first, second} {
		ingressFrontend(t, pool, ingressFrontendOf{group: group, cluster: cluster, domain: domain, user: auth.user, index: i})
	}
	refused("purge with a frontend", purge("admin", restID), gqlPurge("admin", gqlID), http.StatusConflict, "ingress-gateway_purge_conflict")
	_, err := pool.Exec(t.Context(), `DELETE FROM ingress_frontends`)
	require.NoError(t, err)

	purged := purge("admin", restID)
	wantStatus(t, "REST purge", purged, http.StatusOK)
	require.Equal(t, updated.body, purged.body)
	require.Equal(t, byGQL, data(gqlPurge("admin", gqlID), "purgeIngressGateway"))
	wantStatus(t, "REST get of a purged ingress gateway", send("admin", http.MethodGet, "/v2/ingress-gateways/"+restID, ""), http.StatusNotFound)

	var count int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs
		WHERE action_name IN ('update_ingress_gateway', 'purge_ingress_gateway') AND status = 'success'`).Scan(&count))
	require.Equal(t, 6, count)
}
