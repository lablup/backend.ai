package app_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/manager/app"
)

// A request to start an app is read as pending over both APIs, and a stop supersedes it. No
// answer holds a value of the arguments or of the environment variables.
func TestServerReadsTheAppRequestsOfASession(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	created := e.post("user", "/v2/sessions", map[string]any{
		"project_id": e.w.Project, "name": "apps", "image_id": e.w.Image,
		"resources": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}, map[string]any{"slot_name": "mem", "quantity": "1073741824"}},
	})
	wantStatus(t, "create", created, http.StatusCreated)
	id := created.body["id"].(string)
	e.w.Exec(t, `UPDATE sessions SET state = 'running'`)

	const secret = "s3cr3t-value"
	answers := ""
	record := func(r reply) reply {
		answers += e.text(r.body)
		return r
	}
	started := record(e.post("admin", "/v2/sessions/"+id+"/apps/start", map[string]any{
		"name": "ttyd", "arguments": []any{map[string]any{"name": "--token", "values": []any{secret}}},
		"environ": []any{map[string]any{"key": "TOKEN", "value": secret}},
	}))
	wantStatus(t, "start", started, http.StatusAccepted)
	requestID := started.body["id"].(string)

	search := func(token string, body map[string]any) []any {
		r := record(e.post(token, "/v2/sessions/"+id+"/apps/requests/search", body))
		wantStatus(t, "search", r, http.StatusOK)
		return r.body["items"].([]any)
	}
	get := func() reply {
		return record(as(t, "user").do(http.MethodGet, e.base+app.APIPrefix+"/v2/session-app-requests/"+requestID, ""))
	}
	graphql := func(query string, variables map[string]any) reply {
		r := record(e.post("user", "/admin/gql", map[string]any{"query": query, "variables": variables}))
		require.Nil(t, r.body["errors"], e.text(r.body))
		return r
	}
	const byID = `query ($id: UUID!) { sessionAppRequest(id: $id) { status operation environNames argumentNames } }`
	const listed = `query ($id: UUID!) { session(id: $id) { appRequests(orderBy: [{createdAt: ASC}]) { totalCount items { operation status } } } }`

	items := search("user", map[string]any{})
	require.Len(t, items, 1)
	require.Equal(t, "pending", items[0].(map[string]any)["status"])
	read := get()
	wantStatus(t, "get", read, http.StatusOK)
	require.Equal(t, "pending", read.body["status"])
	require.Equal(t, []any{"TOKEN"}, read.body["environ_names"])

	// The start made the ingress of the app, which the user has no READ of.
	const withIngress = `query ($id: UUID!) { sessionAppRequest(id: $id) { ingress { entityId appName frontends { state url } } } }`
	require.NotContains(t, read.body, "ingress_id")
	require.NotContains(t, items[0].(map[string]any), "ingress_id")
	require.Contains(t, e.text(graphql(withIngress, map[string]any{"id": requestID}).body), `"ingress":null`)
	asAdmin := record(as(t, "admin").do(http.MethodGet, e.base+app.APIPrefix+"/v2/session-app-requests/"+requestID, ""))
	wantStatus(t, "get as the admin", asAdmin, http.StatusOK)
	require.Equal(t, started.body["ingress_id"], asAdmin.body["ingress_id"])
	require.NotEmpty(t, started.body["ingress_id"])
	seen := e.text(record(e.post("admin", "/admin/gql", map[string]any{"query": withIngress, "variables": map[string]any{"id": requestID}})).body)
	require.Contains(t, seen, started.body["ingress_id"])
	require.Contains(t, seen, `"state":"PENDING"`)
	require.Contains(t, e.text(graphql(byID, map[string]any{"id": requestID}).body), `"status":"PENDING"`)

	wantStatus(t, "stop", record(e.post("admin", "/v2/sessions/"+id+"/apps/stop", map[string]any{"name": "ttyd"})), http.StatusAccepted)
	require.Equal(t, "superseded", get().body["status"])
	require.Contains(t, e.text(graphql(byID, map[string]any{"id": requestID}).body), `"status":"SUPERSEDED"`)
	items = search("user", map[string]any{"filter": map[string]any{"status": map[string]any{"equals": "superseded"}}, "order_by": []any{map[string]any{"created_at": "asc"}}})
	require.Len(t, items, 1)
	require.Equal(t, requestID, items[0].(map[string]any)["id"])
	list := e.text(graphql(listed, map[string]any{"id": id}).body)
	require.Contains(t, list, `"totalCount":2`)
	require.Contains(t, list, `"SUPERSEDED"`)
	require.Contains(t, list, `"STOP"`)

	require.NotContains(t, answers, secret)
}
