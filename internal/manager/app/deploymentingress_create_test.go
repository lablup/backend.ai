package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

const createDeploymentIngressMutation = `mutation($id: UUID!, $input: CreateDeploymentIngressInput!) { createDeploymentIngress(deploymentId: $id, input: $input) { entityId targetPort frontends { subdomain state ingressGatewayGroupId } } }`

func (f ingressFrontendFixture) createIngress(token string, deployment uuid.UUID, input map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(input)
	require.NoError(f.t, err)
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/deployments/"+deployment.String()+"/ingresses", string(body))
}

// newIngress is the REST input of an ingress of port, nil for the first one, with an address in
// each group.
func newIngress(port *int, groups ...uuid.UUID) map[string]any {
	frontends := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		frontends = append(frontends, map[string]any{"ingress_gateway_group_id": g})
	}
	out := map[string]any{"frontends": frontends}
	if port != nil {
		out["target_port"] = *port
	}
	return out
}

// newIngressGQL is newIngress of the GraphQL input.
func newIngressGQL(port *int, groups ...uuid.UUID) map[string]any {
	frontends := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		frontends = append(frontends, map[string]any{"ingressGatewayGroupId": g})
	}
	out := map[string]any{"frontends": frontends}
	if port != nil {
		out["targetPort"] = *port
	}
	return out
}

// ingressRowsLeft counts the rows a create of an ingress writes.
func (f ingressFrontendFixture) ingressRowsLeft() []int {
	f.t.Helper()
	var out []int
	for _, from := range []string{
		"ingresses", "ingress_backends", "ingress_frontends", "ingress_frontend_subdomains", "ingress_frontend_ports",
		"virtual_entities WHERE entity_type = 'ingress'",
	} {
		var n int
		require.NoError(f.t, f.pool.QueryRow(f.t.Context(), "SELECT count(*) FROM "+from).Scan(&n))
		out = append(out, n)
	}
	return out
}

func TestServerCreatesDeploymentIngresses(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.theirs.UUID, 9000, 9001)

	got := f.createIngress("admin", f.theirs.UUID, newIngress(new(9000), f.web))
	wantStatus(t, "create", got, http.StatusCreated)
	require.EqualValues(t, 9000, got.body["target_port"])
	require.Equal(t, f.theirs.UUID.String(), got.body["target_entity_id"])
	frontends := got.body["frontends"].([]any)
	require.Len(t, frontends, 1)
	require.Equal(t, "pending", frontends[0].(map[string]any)["state"])
	var entries int
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs
		WHERE action_name = 'create_deployment_ingress' AND status = 'success' AND entity_type = 'ingress' AND entity_id = $1`, got.body["id"]).Scan(&entries))
	require.Equal(t, 1, entries)

	gql := f.gql("admin", createDeploymentIngressMutation, map[string]any{"id": f.theirs.UUID, "input": newIngressGQL(new(9001), f.web)})
	require.Nil(t, gql.body["errors"], "%v", gql.body)
	require.EqualValues(t, 9001, gql.body["data"].(map[string]any)["createDeploymentIngress"].(map[string]any)["targetPort"])
}

// A port that has an ingress is a conflict, one with no address included, and the ingress with no
// port and the number of the first port are the same port.
func TestServerRefusesASecondIngressOfAPort(t *testing.T) {
	for what, c := range map[string]struct{ there, asked *int }{
		"the number of the first port after no port": {nil, new(9000)},
		"no port after the number of the first port": {new(9000), nil},
		"the same number": {new(9001), new(9001)},
		"no port twice":   {nil, nil},
	} {
		f := newIngressFrontendFixture(t)
		f.allowWeb()
		f.serve(f.theirs.UUID, 9000, 9001)
		f.ingress(f.theirs, c.there)
		before := f.ingressRowsLeft()

		r := f.createIngress("admin", f.theirs.UUID, newIngress(c.asked, f.web))
		wantStatus(t, what, r, http.StatusConflict)
		gql := f.gql("admin", createDeploymentIngressMutation, map[string]any{"id": f.theirs.UUID, "input": newIngressGQL(c.asked, f.web)})
		require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], what)
		require.Equal(t, []string{"target_port"}, fieldsInUse(t, r.body["data"].(map[string]any)["errors"]), what)
		require.Equal(t, []string{"targetPort"}, fieldsInUse(t, gqlExtensions(t, gql)["errors"]), what)
		require.Equal(t, before, f.ingressRowsLeft(), what)
	}
}

// A create that one of its frontends refuses leaves nothing.
func TestServerRefusesADeploymentIngressWhole(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.theirs.UUID, 9000)
	before := f.ingressRowsLeft()
	refused := func(what string, rest, gqlInput map[string]any, status int) (reply, reply) {
		t.Helper()
		r := f.createIngress("admin", f.theirs.UUID, rest)
		wantStatus(t, what, r, status)
		gql := f.gql("admin", createDeploymentIngressMutation, map[string]any{"id": f.theirs.UUID, "input": gqlInput})
		require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], what)
		require.Equal(t, before, f.ingressRowsLeft(), what)
		return r, gql
	}

	// web is made first and vpn is not allowed.
	refused("a group that is not allowed", newIngress(nil, f.web, f.vpn), newIngressGQL(nil, f.web, f.vpn), http.StatusBadRequest)
	absent, absentGQL := refused("a port the revision does not have", newIngress(new(7000), f.web), newIngressGQL(new(7000), f.web), http.StatusBadRequest)
	require.Equal(t, "target_port", absent.body["data"].(map[string]any)["errors"].([]any)[0].(map[string]any)["field"])
	require.Equal(t, "targetPort", gqlExtensions(t, absentGQL)["errors"].([]any)[0].(map[string]any)["field"])
	_, gql := refused("a group named twice", newIngress(nil, f.web, f.web), newIngressGQL(nil, f.web, f.web), http.StatusBadRequest)
	require.Equal(t, "frontends[1].ingressGatewayGroupId", gqlExtensions(t, gql)["errors"].([]any)[0].(map[string]any)["field"])
	refused("no frontend", newIngress(nil), newIngressGQL(nil), http.StatusBadRequest)
	// The hidden frontend of the fixture holds the name c in web.
	named := newIngress(nil, f.web)
	named["frontends"].([]map[string]any)[0]["subdomain"] = "c"
	namedGQL := newIngressGQL(nil, f.web)
	namedGQL["frontends"].([]map[string]any)[0]["subdomain"] = "c"
	r, _ := refused("a name in use", named, namedGQL, http.StatusConflict)
	require.Equal(t, []string{"frontends[0].subdomain"}, fieldsInUse(t, r.body["data"].(map[string]any)["errors"]))

	_, err := f.pool.Exec(t.Context(), `UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, f.theirs.UUID)
	require.NoError(t, err)
	refused("a terminating deployment", newIngress(nil, f.web), newIngressGQL(nil, f.web), http.StatusConflict)
}

// A revision with no port takes neither a new ingress of the first port nor an address of one,
// and the message does not speak of opening to the public.
func TestServerNamesTheMissingPortOfAnIngress(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.theirs.UUID)
	text := func(r reply) string {
		b, err := json.Marshal(r.body)
		require.NoError(t, err)
		return string(b)
	}
	created := f.createIngress("admin", f.theirs.UUID, newIngress(nil, f.web))
	wantStatus(t, "create", created, http.StatusBadRequest)
	require.Contains(t, text(created), "the active revision has no port for the ingress")
	added := f.create("admin", f.ingress(f.theirs, nil), map[string]any{"ingress_gateway_group_id": f.web})
	wantStatus(t, "add", added, http.StatusBadRequest)
	require.Contains(t, text(added), "the active revision has no port for the ingress")
}

// The create needs the UPDATE of the deployment and the CREATE of an ingress in its project. A
// deployment the caller cannot read answers as one that does not exist.
func TestServerDecidesTheCreateOfADeploymentIngress(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	input := newIngress(new(7000), f.web)
	grant := func(on entity.Type, perm rbac.Permission) {
		seed.NewRole(t, f.pool, seed.Role{Scope: f.project.Runtime(), Users: []entity.UserID{f.member}, Grants: []seed.Grant{{On: on, Perm: perm}}})
	}
	answer := func(what, token string, deployment uuid.UUID, status int) reply {
		t.Helper()
		r := f.createIngress(token, deployment, input)
		wantStatus(t, what, r, status)
		if status != http.StatusCreated {
			gql := f.gql(token, createDeploymentIngressMutation, map[string]any{"id": deployment, "input": newIngressGQL(new(7000), f.web)})
			require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], what)
		}
		return r
	}
	absent := uuid.Must(uuid.NewV7())
	unreadable := answer("a deployment of another project", "user", f.theirs.UUID, http.StatusBadRequest)
	missing := answer("no deployment", "user", absent, http.StatusBadRequest)
	require.Equal(t, unreadable.body["error_code"], missing.body["error_code"])
	require.Equal(t, unreadable.body["msg"], missing.body["msg"])
	answer("no deployment for a superadmin", "admin", absent, http.StatusNotFound)

	answer("the READ of the deployment alone", "user", f.mine.UUID, http.StatusForbidden)
	grant(entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
	answer("the UPDATE without the CREATE of an ingress", "user", f.mine.UUID, http.StatusForbidden)
	grant(ingress.Kind{}.Type(), rbac.PermissionCreate)
	answer("both", "user", f.mine.UUID, http.StatusCreated)
}

// Two creates of the first port, one by its number, wait for the deployment and one succeeds.
func TestOneOfTwoCreatesOfTheSamePortSucceeds(t *testing.T) {
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.theirs.UUID, 9000)
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `SELECT FROM deployments WHERE id = $1 FOR UPDATE`, f.theirs.UUID)
	require.NoError(t, err)
	created := make(chan reply, 2)
	for _, port := range []*int{nil, new(9000)} {
		go func() { created <- f.createIngress("admin", f.theirs.UUID, newIngress(port, f.web)) }()
	}
	require.Eventually(t, func() bool {
		var waiting int
		err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting == 2
	}, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))
	first, second := <-created, <-created
	require.ElementsMatch(t, []int{http.StatusCreated, http.StatusConflict}, []int{first.status, second.status}, "%v %v", first.body, second.body)
}
