package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const createSessionIngressMutation = `mutation($id: UUID!, $input: CreateSessionIngressInput!) {
	createSessionIngress(sessionId: $id, input: $input) { appName frontends { subdomain state } } }`

// The list left out, an empty one and the field of a refusal reach the store and the answer of
// both APIs.
func TestServerCreatesSessionIngresses(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	_, err := f.pool.Exec(t.Context(), `INSERT INTO session_apps (session_id, name, protocol, port, ingress_gateway_group_id)
		VALUES ($1, 'code', 'http', 8080, $2), ($1, 'terminal', 'http', 7681, $2)`, f.session.UUID, f.web)
	require.NoError(t, err)
	create := func(input map[string]any) reply {
		t.Helper()
		body, err := json.Marshal(input)
		require.NoError(t, err)
		return as(t, "admin").do(http.MethodPost, f.base+"/v2/sessions/"+f.session.UUID.String()+"/ingresses", string(body))
	}
	errorFields := func(list any) []any {
		t.Helper()
		items, ok := list.([]any)
		require.True(t, ok, "%v", list)
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = item.(map[string]any)["field"]
		}
		return out
	}

	wantStatus(t, "an empty list", create(map[string]any{"app_name": "code", "frontends": []any{}}), http.StatusBadRequest)
	missing := create(map[string]any{"app_name": "vscode"})
	wantStatus(t, "no such app", missing, http.StatusBadRequest)
	require.Contains(t, errorFields(missing.body["data"].(map[string]any)["errors"]), "app_name")
	gql := f.gql("admin", createSessionIngressMutation, map[string]any{"id": f.session.UUID, "input": map[string]any{"appName": "vscode"}})
	require.Contains(t, errorFields(gqlExtensions(t, gql)["errors"]), "appName")
	gql = f.gql("admin", createSessionIngressMutation, map[string]any{"id": f.session.UUID, "input": map[string]any{"appName": "code", "frontends": []any{}}})
	require.NotNil(t, gql.body["errors"], "%v", gql.body)

	made := create(map[string]any{"app_name": "code"})
	wantStatus(t, "the saved group", made, http.StatusCreated)
	require.Equal(t, "code", made.body["app_name"])
	require.Equal(t, "session", made.body["target_entity_type"])
	require.Len(t, made.body["frontends"], 1)
	wantStatus(t, "a second ingress of the app", create(map[string]any{"app_name": "code"}), http.StatusConflict)

	gql = f.gql("admin", createSessionIngressMutation, map[string]any{"id": f.session.UUID, "input": map[string]any{
		"appName": "terminal", "frontends": []any{map[string]any{"ingressGatewayGroupId": f.web, "subdomain": "term"}},
	}})
	require.Nil(t, gql.body["errors"], "%v", gql.body)
	require.Equal(t, map[string]any{"appName": "terminal", "frontends": []any{map[string]any{"subdomain": "term", "state": "PENDING"}}},
		gql.body["data"].(map[string]any)["createSessionIngress"])
}
