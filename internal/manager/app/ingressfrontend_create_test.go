package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
)

func (f ingressFrontendFixture) create(token string, ingressID uuid.UUID, input map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(input)
	require.NoError(f.t, err)
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/ingresses/"+ingressID.String()+"/ingress-frontends", string(body))
}

// ingress makes an ingress of the port of the target with no address, in the project of the
// target. A nil port is the first one of the revision.
func (f ingressFrontendFixture) ingress(target entity.RuntimeID, port *int) uuid.UUID {
	f.t.Helper()
	rows := ingressFrontendRows{t: f.t, pool: f.pool}
	id := rows.scan(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ($1, $2) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) SELECT entity_type, entity_id, $3::integer, id FROM i RETURNING ingress_id`,
		string(target.Type), target.UUID, port)
	table := "deployments"
	if target.Type == (entity.SessionKind{}).Type() {
		table = "sessions"
	}
	project := rows.scan(`SELECT project_id FROM `+table+` WHERE id = $1`, target.UUID)
	rows.provision(entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: id}, entity.NewID[entity.ProjectKind](project))
	return id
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

func TestServerAddsIngressFrontends(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 8000, 9000, 9001)
	app, other, third, gone := f.ingress(f.mine, new(9000)), f.ingress(f.theirs, new(9000)), f.ingress(f.mine, new(9001)), f.ingress(f.mine, new(9999))
	in := func(more map[string]any) map[string]any {
		out := map[string]any{"ingress_gateway_group_id": f.web}
		for k, v := range more {
			out[k] = v
		}
		return out
	}

	named := f.create("admin", app, in(map[string]any{"subdomain": "api", "port": 8443}))
	wantStatus(t, "add with a name", named, http.StatusCreated)
	require.Equal(t, "api", named.body["subdomain"])
	require.Equal(t, "pending", named.body["state"])
	require.Equal(t, app.String(), named.body["ingress_id"])
	require.EqualValues(t, 8443, named.body["port"])
	require.EqualValues(t, 9000, named.body["target_port"])
	require.Nil(t, named.body["url"])

	taken := f.create("admin", other, in(map[string]any{"subdomain": "api"}))
	wantStatus(t, "a name in use", taken, http.StatusConflict)
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, taken.body["data"].(map[string]any)["errors"]))
	strict := f.create("admin", other, in(map[string]any{"port": 8443}))
	wantStatus(t, "a strict port in use", strict, http.StatusConflict)
	require.Equal(t, []string{"port"}, fieldsInUse(t, strict.body["data"].(map[string]any)["errors"]))
	preferred := f.create("admin", other, in(map[string]any{"port": 8443, "port_enforcement": "preferred"}))
	wantStatus(t, "a preferred port in use", preferred, http.StatusCreated)
	require.EqualValues(t, 8444, preferred.body["port"])

	second := f.create("admin", app, in(nil))
	wantStatus(t, "a second address in the group", second, http.StatusConflict)
	require.Equal(t, []string{"ingress_gateway_group_id"}, fieldsInUse(t, second.body["data"].(map[string]any)["errors"]))
	for _, c := range []struct {
		what    string
		ingress uuid.UUID
		input   map[string]any
		status  int
	}{
		{"a port the revision does not have", gone, in(nil), http.StatusBadRequest},
		{"a port outside the pool", third, in(map[string]any{"port": 9443}), http.StatusBadRequest},
		{"a group that is not allowed", third, map[string]any{"ingress_gateway_group_id": f.vpn}, http.StatusBadRequest},
	} {
		wantStatus(t, c.what, f.create("admin", c.ingress, c.input), c.status)
	}

	// GraphQL answers the field of a value in use in extensions.errors.
	gql := f.gql("admin", addFrontendMutation, map[string]any{"id": third, "input": map[string]any{"ingressGatewayGroupId": f.web, "subdomain": "api"}})
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, gqlExtensions(t, gql)["errors"]))
	gql = f.gql("admin", addFrontendMutation, map[string]any{"id": third, "input": map[string]any{"ingressGatewayGroupId": f.web}})
	require.Nil(t, gql.body["errors"], "%v", gql.body)
	require.Equal(t, third.String(), gql.body["data"].(map[string]any)["createIngressFrontend"].(map[string]any)["ingressId"])
}

const addFrontendMutation = `mutation($id: UUID!, $input: CreateIngressFrontendInput!) { createIngressFrontend(ingressId: $id, input: $input) { ingressId subdomain state } }`

// The ingress of the first port of a revision with no port set and the one with its number are
// the same port, and each takes no address in a group where the other has one.
func TestServerRefusesASecondAddressOfTheFirstPort(t *testing.T) {
	for _, taken := range []string{"no port", "the number"} {
		f := newIngressFrontendFixture(t)
		f.allowWeb()
		f.serve(f.theirs.UUID, 9000, 9001)
		unset, numbered := f.ingress(f.theirs, nil), f.ingress(f.theirs, new(9000))
		holder, asked := unset, numbered
		if taken == "the number" {
			holder, asked = numbered, unset
		}
		input := map[string]any{"ingress_gateway_group_id": f.web}
		wantStatus(t, taken, f.create("admin", holder, input), http.StatusCreated)

		refused := f.create("admin", asked, input)
		wantStatus(t, "the first port, taken by "+taken, refused, http.StatusConflict)
		require.Equal(t, []string{"ingress_gateway_group_id"}, fieldsInUse(t, refused.body["data"].(map[string]any)["errors"]))
		gql := f.gql("admin", addFrontendMutation, map[string]any{"id": asked, "input": map[string]any{"ingressGatewayGroupId": f.web}})
		require.Equal(t, []string{"ingressGatewayGroupId"}, fieldsInUse(t, gqlExtensions(t, gql)["errors"]))
		wantStatus(t, "another port", f.create("admin", f.ingress(f.theirs, new(9001)), input), http.StatusCreated)
	}
}

func TestServerRefusesAnIngressFrontendTheDeploymentCannotTake(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 9000, 5900)
	_, err := f.pool.Exec(t.Context(), `UPDATE deployment_revision_ports SET protocol = 'tcp' WHERE port = 5900`)
	require.NoError(t, err)
	app, tcp, deleting := f.ingress(f.mine, new(9000)), f.ingress(f.mine, new(5900)), f.ingress(f.mine, new(7000))
	input := map[string]any{"ingress_gateway_group_id": f.web}

	refused := func(what string, id uuid.UUID, status int) {
		t.Helper()
		r := f.create("admin", id, input)
		wantStatus(t, what, r, status)
		gql := f.gql("admin", addFrontendMutation, map[string]any{"id": id, "input": map[string]any{"ingressGatewayGroupId": f.web}})
		require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], what)
	}
	refused("a TCP port", tcp, http.StatusBadRequest)
	ofSession := ingressFrontendRows{t: t, pool: f.pool}.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, f.ofSession)
	refused("an ingress of a session", ofSession, http.StatusBadRequest)
	_, err = f.pool.Exec(t.Context(), `UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, deleting)
	require.NoError(t, err)
	refused("an ingress being deleted", deleting, http.StatusConflict)
	_, err = f.pool.Exec(t.Context(), `UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, f.mine.UUID)
	require.NoError(t, err)
	refused("a terminating deployment", app, http.StatusConflict)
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
	app := f.ingress(f.mine, new(9000))
	go func() {
		created <- f.create("admin", app, map[string]any{"ingress_gateway_group_id": f.web})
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
