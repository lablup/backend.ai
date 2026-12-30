package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func (f ingressFrontendFixture) create(token string, deployment uuid.UUID, input map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(input)
	require.NoError(f.t, err)
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/deployments/"+deployment.String()+"/ingress-frontends", string(body))
}

// allowWeb gives web a pool and lets the domain and the projects of both deployments use it.
func (f ingressFrontendFixture) allowWeb() {
	f.t.Helper()
	_, err := f.pool.Exec(f.t.Context(), `UPDATE ingress_gateway_groups SET https_ports = '{8443,8444}' WHERE id = $1`, f.web)
	require.NoError(f.t, err)
	_, err = f.pool.Exec(f.t.Context(), `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT $1::uuid, s.type, s.id FROM deployments d
		CROSS JOIN LATERAL (VALUES ('domain', d.domain_id), ('project', d.project_id)) AS s(type, id)
		WHERE d.id = ANY($2::uuid[])
		ON CONFLICT DO NOTHING`, f.web, []uuid.UUID{f.mine.UUID, f.theirs.UUID})
	require.NoError(f.t, err)
}

// fieldsInUse is the fields of `data.errors` or `extensions.errors` of the rule in_use.
func fieldsInUse(t *testing.T, list any) []string {
	t.Helper()
	var out []string
	items, ok := list.([]any)
	require.True(t, ok, "%v", list)
	for _, item := range items {
		e := item.(map[string]any)
		require.Equal(t, "in_use", e["rule"])
		out = append(out, e["field"].(string))
	}
	return out
}

func TestServerCreatesIngressFrontends(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 8000, 9000, 9001)
	in := func(port int, more map[string]any) map[string]any {
		out := map[string]any{"ingress_gateway_group_id": f.web, "target_port": port}
		for k, v := range more {
			out[k] = v
		}
		return out
	}

	named := f.create("admin", f.mine.UUID, in(9000, map[string]any{"subdomain": "api", "port": 8443}))
	wantStatus(t, "create with a name", named, http.StatusCreated)
	require.Equal(t, "api", named.body["subdomain"])
	require.Equal(t, "pending", named.body["state"])
	require.EqualValues(t, 8443, named.body["port"])
	require.EqualValues(t, 9000, named.body["target_port"])
	require.Nil(t, named.body["url"])

	taken := f.create("admin", f.theirs.UUID, in(9000, map[string]any{"subdomain": "api"}))
	wantStatus(t, "a name in use", taken, http.StatusConflict)
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, taken.body["data"].(map[string]any)["errors"]))

	strict := f.create("admin", f.theirs.UUID, in(9000, map[string]any{"port": 8443}))
	wantStatus(t, "a strict port in use", strict, http.StatusConflict)
	require.Equal(t, []string{"port"}, fieldsInUse(t, strict.body["data"].(map[string]any)["errors"]))
	preferred := f.create("admin", f.theirs.UUID, in(9000, map[string]any{"port": 8443, "port_enforcement": "preferred"}))
	wantStatus(t, "a preferred port in use", preferred, http.StatusCreated)
	require.EqualValues(t, 8444, preferred.body["port"])

	for _, c := range []struct {
		what, token string
		deployment  uuid.UUID
		input       map[string]any
		status      int
	}{
		{"a port the revision does not have", "admin", f.mine.UUID, in(9999, nil), http.StatusBadRequest},
		{"a port outside the pool", "admin", f.mine.UUID, in(9001, map[string]any{"port": 9443}), http.StatusBadRequest},
		{"a group that is not allowed", "admin", f.mine.UUID, map[string]any{"ingress_gateway_group_id": f.vpn, "target_port": 9001}, http.StatusBadRequest},
		{"a second frontend of the port", "admin", f.mine.UUID, in(9000, nil), http.StatusConflict},
		{"no update of the deployment", "user", f.mine.UUID, in(9001, nil), http.StatusForbidden},
		{"a deployment the user cannot read", "user", f.theirs.UUID, in(9001, map[string]any{"subdomain": "api"}), http.StatusForbidden},
	} {
		wantStatus(t, c.what, f.create(c.token, c.deployment, c.input), c.status)
	}

	// GraphQL answers the field of a value in use in extensions.errors.
	body, err := json.Marshal(map[string]any{
		"query":     `mutation($id: UUID!, $input: CreateIngressFrontendInput!) { createIngressFrontend(deploymentId: $id, input: $input) { subdomain state } }`,
		"variables": map[string]any{"id": f.mine.UUID, "input": map[string]any{"ingressGatewayGroupId": f.web, "targetPort": 9001, "subdomain": "api"}},
	})
	require.NoError(t, err)
	r := as(t, "admin").do(http.MethodPost, f.base+"/admin/gql", string(body))
	wantStatus(t, "create over GraphQL", r, http.StatusOK)
	errs, ok := r.body["errors"].([]any)
	require.True(t, ok, "%v", r.body)
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, errs[0].(map[string]any)["extensions"].(map[string]any)["errors"]))
}

// The frontend of the first port of a revision is on a backend of its own, and a create of that
// port by its number in the same group is refused.
func TestServerRefusesASecondAddressOfTheFirstPort(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.theirs.UUID, 9000, 9001)
	ingressFrontendRows{t: t, pool: f.pool}.add(ingressFrontendRow{target: f.theirs, group: f.web, subdomain: "first", listen: 443, state: "applied"})

	first := f.create("admin", f.theirs.UUID, map[string]any{"ingress_gateway_group_id": f.web, "target_port": 9000})
	wantStatus(t, "the first port", first, http.StatusConflict)
	require.Equal(t, []string{"target_port"}, fieldsInUse(t, first.body["data"].(map[string]any)["errors"]))
	other := f.create("admin", f.theirs.UUID, map[string]any{"ingress_gateway_group_id": f.web, "target_port": 9001})
	wantStatus(t, "another port", other, http.StatusCreated)
	again := f.create("admin", f.theirs.UUID, map[string]any{"ingress_gateway_group_id": f.web, "target_port": 9001})
	wantStatus(t, "a port of a frontend again", again, http.StatusConflict)
	require.Equal(t, []string{"target_port"}, fieldsInUse(t, again.body["data"].(map[string]any)["errors"]))

	gql := f.gql("admin", `mutation($id: UUID!, $input: CreateIngressFrontendInput!) { createIngressFrontend(deploymentId: $id, input: $input) { state } }`,
		map[string]any{"id": f.theirs.UUID, "input": map[string]any{"ingressGatewayGroupId": f.web, "targetPort": 9001}})
	require.Equal(t, []string{"targetPort"}, fieldsInUse(t, gqlExtensions(t, gql)["errors"]))
}

func TestServerRefusesAnIngressFrontendTheDeploymentCannotTake(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 9000, 5900)
	_, err := f.pool.Exec(t.Context(), `UPDATE deployment_revision_ports SET protocol = 'tcp' WHERE port = 5900`)
	require.NoError(t, err)
	input := func(port int) map[string]any {
		return map[string]any{"ingress_gateway_group_id": f.web, "target_port": port}
	}

	wantStatus(t, "a TCP port", f.create("admin", f.mine.UUID, input(5900)), http.StatusBadRequest)
	_, err = f.pool.Exec(t.Context(), `UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, f.mine.UUID)
	require.NoError(t, err)
	wantStatus(t, "a terminating deployment", f.create("admin", f.mine.UUID, input(9000)), http.StatusConflict)
}

// serve makes revision rows of the ports the target revision of the deployment.
func (f ingressFrontendFixture) serve(deployment uuid.UUID, ports ...int) {
	f.t.Helper()
	rows := ingressFrontendRows{t: f.t, pool: f.pool}
	revision := rows.scan(`INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES ($1, 1) RETURNING id`, deployment)
	for i, port := range ports {
		_, err := f.pool.Exec(f.t.Context(), `INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
			VALUES ($1, $2, $3, 'http')`, revision, i, port)
		require.NoError(f.t, err)
	}
	_, err := f.pool.Exec(f.t.Context(), `UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, deployment, revision)
	require.NoError(f.t, err)
}

// A create waits for a write of the deployment before it locks the group, the order of the
// writes of the deployment, so that one that locks the group afterwards does not deadlock.
func TestACreateOfAnIngressFrontendAndAWriteOfTheDeploymentDoNotDeadlock(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	// The store runs a write again after a deadlock, so this transaction finds one first.
	_, err = tx.Exec(ctx, `SET LOCAL deadlock_timeout = '10ms'`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT FROM deployments WHERE id = $1 FOR UPDATE`, f.mine.UUID)
	require.NoError(t, err)
	created := make(chan reply, 1)
	go func() {
		created <- f.create("admin", f.mine.UUID, map[string]any{"ingress_gateway_group_id": f.web, "target_port": 9000})
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	_, err = tx.Exec(ctx, `SELECT FROM ingress_gateway_groups WHERE id = $1 FOR UPDATE`, f.web)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	wantStatus(t, "create", <-created, http.StatusCreated)
}
