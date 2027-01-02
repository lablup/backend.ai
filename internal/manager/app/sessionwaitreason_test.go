package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/manager/app"
)

// The reason of a wait is the same over REST and GraphQL, hidden parts included, and is null for
// a session that does not wait.
func TestServerReadsTheWaitReasonOfASession(t *testing.T) {
	e := newRecipeStartEnv(t)
	created := e.post("user", "/v2/sessions", map[string]any{
		"project_id": e.w.Project, "name": "waiting", "image_id": e.w.Image,
		"resources": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}, map[string]any{"slot_name": "mem", "quantity": "1073741824"}},
	})
	wantStatus(t, "create", created, http.StatusCreated)
	id := created.body["id"].(string)
	// A session the user has no READ of, and a policy of the user the user has no READ of.
	hidden := e.w.Session(t, e.w.Group, "hidden-dependency").ID
	e.w.Exec(t, `WITH p AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES ('wait-limit', 'UNLIMITED') RETURNING id)
		UPDATE users SET resource_policy_id = p.id FROM p WHERE users.id = @id`, pgx.NamedArgs{"id": e.w.User})

	const query = `query ($id: UUID!) { session(id: $id) { waitReason { kind message } } }`
	// read returns the reason both APIs answer to the token: nil, or its kind and message.
	read := func(token string) any {
		t.Helper()
		rest := as(t, token).do(http.MethodGet, e.base+app.APIPrefix+"/v2/sessions/"+id, "")
		wantStatus(t, "get", rest, http.StatusOK)
		require.Contains(t, rest.body, "wait_reason")
		graphql := e.post(token, "/admin/gql", map[string]any{"query": query, "variables": map[string]any{"id": id}})
		require.Nil(t, graphql.body["errors"], e.text(graphql.body))
		reason := graphql.body["data"].(map[string]any)["session"].(map[string]any)["waitReason"]
		if m, ok := reason.(map[string]any); ok {
			m["kind"] = strings.ToLower(m["kind"].(string))
		}
		require.Equal(t, rest.body["wait_reason"], reason)
		return reason
	}
	wait := func(kind string, depends any, scope any) {
		t.Helper()
		e.w.Exec(t, `DELETE FROM session_wait_reasons`)
		e.w.Exec(t, `INSERT INTO session_wait_reasons (session_id, kind, message, depends_on, limit_scope) VALUES (@id, @kind, 'why', @depends, @scope)`,
			pgx.NamedArgs{"id": id, "kind": kind, "depends": depends, "scope": scope})
	}
	reason := func(kind string, message any) any { return map[string]any{"kind": kind, "message": message} }

	require.Nil(t, read("user"), "pending with no reason")
	wait("no_agent", nil, nil)
	require.Equal(t, reason("no_agent", "why"), read("user"))
	wait("dependency", hidden, nil)
	require.Equal(t, reason("dependency", nil), read("user"))
	require.Equal(t, reason("dependency", "why"), read("admin"))
	wait("resource_limit", nil, "user")
	require.Equal(t, reason("resource_limit", nil), read("user"))
	require.Equal(t, reason("resource_limit", "why"), read("admin"))

	e.w.Exec(t, `UPDATE sessions SET state = 'running' WHERE id = @id`, pgx.NamedArgs{"id": id})
	require.Nil(t, read("user"), "running")
}
