package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const ingressFrontendUseFields = `fieldId url ingressGateway { entityId kind executionEnvironmentId } previousAddress { ingressGatewayGroupId ingressGatewayGroupName ingressGatewayGroupPurpose subdomain port }`

// readBoth reads one frontend over both APIs and returns the GraphQL node, which is that of REST
// in its names, and the two bodies.
func (f *accessTokenFixture) readBoth(user, id string) (map[string]any, string) {
	f.t.Helper()
	rest := f.rest(user, http.MethodGet, "ingress-frontends/"+id, "")
	require.Equal(f.t, http.StatusOK, rest.status, "code %q", rest.code)
	gql := f.gql(user, `query($id: UUID!) { ingressFrontend(id: $id) { `+ingressFrontendUseFields+` } }`, map[string]any{"id": id})
	require.Empty(f.t, gql.code)
	require.Equal(f.t, gql.data["url"], rest.data["url"])
	if g, ok := gql.data["ingressGateway"].(map[string]any); ok {
		require.Equal(f.t, map[string]any{"id": g["entityId"], "kind": g["kind"], "execution_environment_id": g["executionEnvironmentId"]}, rest.data["ingress_gateway"])
	} else {
		require.Nil(f.t, rest.data["ingress_gateway"])
	}
	if p, ok := gql.data["previousAddress"].(map[string]any); ok {
		require.Equal(f.t, map[string]any{
			"ingress_gateway_group_id": p["ingressGatewayGroupId"], "ingress_gateway_group_name": p["ingressGatewayGroupName"],
			"ingress_gateway_group_purpose": "authenticated", "subdomain": p["subdomain"], "port": p["port"],
		}, rest.data["previous_address"])
	} else {
		require.Nil(f.t, rest.data["previous_address"])
	}
	body, err := json.Marshal([]any{rest.data, gql.data})
	require.NoError(f.t, err)
	return gql.data, string(body)
}

// A user the ingress alone is shared with reads its addresses, the ingress gateway in use and the
// previous address, and nothing else of the ingress gateway, and issues a token.
//
//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerReadsIngressFrontendsByTheIngress(t *testing.T) {
	f := newAccessTokenFixture(t)
	web := f.group.String()
	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateway-groups",
		`{"name":"open","purpose":"public","network":"external","wildcard_domain":"open.example.com"}`)
	wantStatus(t, "group", r, http.StatusCreated)
	open := r.body["id"].(string)
	cluster := ingressGatewayCluster(t, f.rows.pool, "read-cluster")
	r = as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateways",
		`{"ingress_gateway_group_id":"`+web+`","execution_environment_id":"`+cluster+`","kind":"kubernetes","gateway":{"namespace":"backend-ai","name":"hidden-gateway-name"}}`)
	wantStatus(t, "gateway", r, http.StatusCreated)
	gateway := r.body["id"].(string)
	f.exec(`UPDATE resource_groups SET execution_environment_id = $1`, cluster)

	frontendOf := func(ingressID string) string {
		return f.rows.scan(`SELECT id FROM ingress_frontends WHERE ingress_id = $1 AND ingress_gateway_group_id = $2`, ingressID, web).String()
	}
	ofDeployment, ofSession := frontendOf(f.deployment), frontendOf(f.session)
	// The group open has no ingress gateway in the cluster. moved left the group web and keeps
	// that address open; the one of addressless was never open.
	f.secondAddress(f.deployment, movedAddress{group: open, subdomain: "moved", previous: web, open: true})
	f.secondAddress(f.addressless, movedAddress{group: open, subdomain: "never", previous: web})
	movedOf := func(ingressID string) string {
		return f.rows.scan(`SELECT id FROM ingress_frontends WHERE ingress_id = $1 AND ingress_gateway_group_id = $2`, ingressID, open).String()
	}
	moved := movedOf(f.deployment)

	f.newUser("sharee")
	f.share(f.deployment, "sharee")
	f.share(f.session, "sharee")

	inUse := map[string]any{"entityId": gateway, "kind": "kubernetes", "executionEnvironmentId": cluster}
	for _, id := range []string{ofDeployment, ofSession} {
		node, body := f.readBoth("sharee", id)
		require.Equal(t, inUse, node["ingressGateway"])
		require.Nil(t, node["previousAddress"])
		require.NotContains(t, body, "hidden-gateway-name")
		require.NotContains(t, body, "backend-ai")
		require.NotContains(t, body, "settings")
	}
	node, body := f.readBoth("sharee", moved)
	require.Nil(t, node["ingressGateway"])
	require.Equal(t, "https://old.example.com", node["url"])
	require.Equal(t, map[string]any{
		"ingressGatewayGroupId": web, "ingressGatewayGroupName": "web", "ingressGatewayGroupPurpose": "AUTHENTICATED", "subdomain": "moved-old", "port": 443.0,
	}, node["previousAddress"])
	require.NotContains(t, body, "hidden-gateway-name")
	node, _ = f.readBoth("admin", movedOf(f.addressless))
	require.Nil(t, node["previousAddress"])

	// The ingress lists the same addresses, and the user reads neither the target, the group nor
	// the ingress gateway.
	of := f.gql("sharee", `query($id: UUID!) { ingress(id: $id) { frontends { `+ingressFrontendUseFields+` } } }`, map[string]any{"id": f.deployment})
	require.Empty(t, of.code)
	require.Len(t, of.data["frontends"], 2)
	target := f.rows.scan(`SELECT entity_id FROM ingresses WHERE id = $1`, f.deployment)
	for query, id := range map[string]any{
		`query($id: UUID!) { deployment(id: $id) { name } }`:          target,
		`query($id: UUID!) { ingressGatewayGroup(id: $id) { name } }`: web,
		`query($id: UUID!) { ingressGateway(id: $id) { settings } }`:  gateway,
	} {
		require.NotEmpty(t, f.gql("sharee", query, map[string]any{"id": id}).code, query)
	}

	// The user issues a token for the app.
	f.issued(f.issueMy("sharee", f.deployment, ""))

	// The READ of the target without that of the ingress reads no address.
	require.Equal(t, http.StatusBadRequest, f.rest("targeter", http.MethodGet, "ingress-frontends/"+ofDeployment, "").status)
	page := f.rest("targeter", http.MethodPost, "deployments/"+target.String()+"/ingress-frontends/search", `{}`)
	require.Equal(t, http.StatusOK, page.status, "code %q", page.code)
	require.EqualValues(t, 0, page.data["total_count"])
	require.Equal(t, http.StatusForbidden, f.rest("outsider", http.MethodPost, "deployments/"+uuid.Must(uuid.NewV7()).String()+"/ingress-frontends/search", `{}`).status)
}
