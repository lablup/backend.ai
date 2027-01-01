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

func (f ingressFrontendFixture) gql(token, query string, variables map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	require.NoError(f.t, err)
	r := as(f.t, token).do(http.MethodPost, f.base+"/admin/gql", string(body))
	wantStatus(f.t, query, r, http.StatusOK)
	return r
}

// gqlExtensions is the extensions of the first error of a reply.
func gqlExtensions(t *testing.T, r reply) map[string]any {
	t.Helper()
	errs, ok := r.body["errors"].([]any)
	require.True(t, ok, "%v", r.body)
	return errs[0].(map[string]any)["extensions"].(map[string]any)
}

func (f ingressFrontendFixture) update(token, id string, input map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(input)
	require.NoError(f.t, err)
	return as(f.t, token).do(http.MethodPatch, f.base+"/v2/ingress-frontends/"+id, string(body))
}

func (f ingressFrontendFixture) purge(token, id string) reply {
	f.t.Helper()
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/ingress-frontends/"+id+"/purge", "")
}

// previous is the previous name and port of a frontend as `name:port`, and empty with none.
func (f ingressFrontendFixture) previous(id string) string {
	f.t.Helper()
	var out string
	require.NoError(f.t, f.pool.QueryRow(f.t.Context(),
		`SELECT coalesce(previous_subdomain || ':' || previous_port, '') FROM ingress_frontends WHERE id = $1`, id).Scan(&out))
	return out
}

func TestServerUpdatesIngressFrontends(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 8000, 9000)
	f.serve(f.theirs.UUID, 9000, 9001, 9002)
	in := func(name string, listen int) map[string]any {
		return map[string]any{"ingress_gateway_group_id": f.web, "subdomain": name, "port": listen}
	}
	app, first, second := f.ingress(f.mine, new(9000)), f.ingress(f.theirs, new(9000)), f.ingress(f.theirs, new(9001))
	made := f.create("admin", app, in("p1", 8443))
	wantStatus(t, "create", made, http.StatusCreated)
	id := made.body["id"].(string)
	_, err := f.pool.Exec(t.Context(), `UPDATE ingress_frontends SET state = 'applied', url = 'https://p1.web.example.com:8443' WHERE id = $1`, id)
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), `INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at)
		VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), sha256('x'), now() + interval '1 day')`, id)
	require.NoError(t, err)

	moved := f.update("admin", id, map[string]any{"subdomain": "p2", "port": 8444})
	wantStatus(t, "update", moved, http.StatusOK)
	require.Equal(t, id, moved.body["id"])
	require.Equal(t, "p2", moved.body["subdomain"])
	require.EqualValues(t, 8444, moved.body["port"])
	require.Equal(t, "pending", moved.body["state"])
	require.Equal(t, "https://p1.web.example.com:8443", moved.body["url"])
	require.Equal(t, "p1:8443", f.previous(id))
	var tokens int
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_access_tokens WHERE ingress_id = (SELECT ingress_id FROM ingress_frontends WHERE id = $1)`, id).Scan(&tokens))
	require.Equal(t, 1, tokens)

	// The previous name and port stay held, and a later update keeps the first address.
	taken := f.create("admin", first, in("p1", 443))
	wantStatus(t, "the previous name", taken, http.StatusConflict)
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, taken.body["data"].(map[string]any)["errors"]))
	wantStatus(t, "the previous port", f.create("admin", first, in("q", 8443)), http.StatusConflict)
	wantStatus(t, "a second update", f.update("admin", id, map[string]any{"subdomain": "p3"}), http.StatusOK)
	require.Equal(t, "p1:8443", f.previous(id))
	wantStatus(t, "the name between", f.create("admin", first, in("p2", 443)), http.StatusCreated)
	back := f.update("admin", id, map[string]any{"subdomain": "p1", "port": 8443})
	wantStatus(t, "back to the first address", back, http.StatusOK)
	require.Empty(t, f.previous(id))

	other := f.create("admin", second, in("o", 8444))
	wantStatus(t, "the freed port", other, http.StatusCreated)
	name := f.update("admin", id, map[string]any{"subdomain": "o"})
	wantStatus(t, "a name in use", name, http.StatusConflict)
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, name.body["data"].(map[string]any)["errors"]))
	strict := f.update("admin", id, map[string]any{"port": 8444})
	wantStatus(t, "a strict port in use", strict, http.StatusConflict)
	require.Equal(t, []string{"port"}, fieldsInUse(t, strict.body["data"].(map[string]any)["errors"]))
	_, err = f.pool.Exec(t.Context(), `UPDATE ingress_gateway_groups SET https_ports = '{8443,8444,8445}' WHERE id = $1`, f.web)
	require.NoError(t, err)
	// preferred keeps the current port, so the request changes nothing, the first time and again.
	_, err = f.pool.Exec(t.Context(), `UPDATE ingress_frontends SET state = 'applied' WHERE id = $1`, id)
	require.NoError(t, err)
	for range 2 {
		preferred := f.update("admin", id, map[string]any{"port": 8444, "port_enforcement": "preferred"})
		wantStatus(t, "a preferred port in use", preferred, http.StatusOK)
		require.EqualValues(t, 8443, preferred.body["port"])
		require.Equal(t, "applied", preferred.body["state"])
		require.Empty(t, f.previous(id))
	}

	gql := f.gql("admin", `mutation($id: UUID!) { updateIngressFrontend(id: $id, input: {port: 443}) { port state } }`, map[string]any{"id": id})
	require.Nil(t, gql.body["errors"], "%v", gql.body)

	wantStatus(t, "a port outside the pool", f.update("admin", id, map[string]any{"port": 9443}), http.StatusBadRequest)
	// The user reads the deployment and holds nothing on the ingress, then reads the ingress.
	wantStatus(t, "an ingress the user cannot read", f.update("user", id, map[string]any{"subdomain": "u"}), http.StatusBadRequest)
	wantStatus(t, "purge of an ingress the user cannot read", f.purge("user", id), http.StatusBadRequest)
	grantIngressRead(t, ingressFrontendRows{t: t, pool: f.pool}, f.project.Runtime(), f.member)
	wantStatus(t, "no update of the ingress", f.update("user", id, map[string]any{"subdomain": "u"}), http.StatusForbidden)
	wantStatus(t, "an ingress of another project", f.update("user", f.hidden, map[string]any{"subdomain": "u"}), http.StatusBadRequest)
	_, err = f.pool.Exec(t.Context(), `UPDATE sessions SET desired_state = 'terminated' WHERE id = $1`, f.session.UUID)
	require.NoError(t, err)
	wantStatus(t, "a session being terminated", f.update("admin", f.ofSession, map[string]any{"subdomain": "u"}), http.StatusConflict)
	_, err = f.pool.Exec(t.Context(), `DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1`, f.web)
	require.NoError(t, err)
	wantStatus(t, "a group no longer allowed", f.update("admin", id, map[string]any{"subdomain": "u"}), http.StatusBadRequest)

	wantStatus(t, "purge without the update", f.purge("user", id), http.StatusForbidden)
	wantStatus(t, "purge of a hidden one", f.purge("user", f.hidden), http.StatusBadRequest)
	ofSession := f.purge("admin", f.ofSession)
	wantStatus(t, "purge of a session one", ofSession, http.StatusAccepted)
	require.Equal(t, "releasing", ofSession.body["state"])
	released := f.purge("admin", id)
	wantStatus(t, "purge", released, http.StatusAccepted)
	require.Equal(t, "releasing", released.body["state"])
	wantStatus(t, "purge again", f.purge("admin", id), http.StatusConflict)
	wantStatus(t, "update while releasing", f.update("admin", id, map[string]any{"subdomain": "u"}), http.StatusConflict)

	gql = f.gql("admin", `mutation($id: UUID!) { purgeIngressFrontend(id: $id) { state } }`, map[string]any{"id": other.body["id"]})
	require.Nil(t, gql.body["errors"], "%v", gql.body)
}

func TestServerKeepsThePortOfAnIngressFrontendForAPreferredPortInUse(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 9000, 9001, 9002)
	create := func(port, listen int) string {
		r := f.create("admin", f.ingress(f.mine, new(port)), map[string]any{"ingress_gateway_group_id": f.web, "port": listen})
		wantStatus(t, "create", r, http.StatusCreated)
		return r.body["id"].(string)
	}
	pool := func(ports string) {
		_, err := f.pool.Exec(t.Context(), `UPDATE ingress_gateway_groups SET https_ports = $2::integer[] WHERE id = $1`, f.web, ports)
		require.NoError(t, err)
	}
	prefer := func(what, id string, ask, want int) {
		r := f.update("admin", id, map[string]any{"port": ask, "port_enforcement": "preferred"})
		wantStatus(t, what, r, http.StatusOK)
		require.EqualValues(t, want, r.body["port"], what)
	}
	id := create(9000, 8443)
	made := f.create("admin", f.ingress(f.mine, new(9001)), map[string]any{"ingress_gateway_group_id": f.web, "port": 8444})
	wantStatus(t, "create", made, http.StatusCreated)
	other, second := made.body["id"].(string), made.body["ingress_id"].(string)
	prefer("the current port is the one left", id, 8444, 8443)
	prefer("a current port of 443", create(9002, 443), 8444, 443)
	// The current port left the pool, so a free one is taken.
	_, err := f.pool.Exec(t.Context(), `DELETE FROM ingress_frontends WHERE id = $1`, other)
	require.NoError(t, err)
	r := f.create("admin", uuid.MustParse(second), map[string]any{"ingress_gateway_group_id": f.web, "port": 8444})
	wantStatus(t, "create", r, http.StatusCreated)
	held := r.body["id"].(string)
	pool("{8444,8445}")
	prefer("the current port left the pool", id, 8444, 8445)
	require.NotEmpty(t, held)
}

// An update and a purge wait for a write of the deployment before they lock the group and the
// frontends, so that a change of the replica ratio or of the group does not deadlock with them.
func TestAChangeOfAnIngressFrontendAndAWriteOfTheDeploymentDoNotDeadlock(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	for _, c := range []struct {
		what   string
		change func() reply
		status int
	}{
		{"update", func() reply { return f.update("admin", f.pending, map[string]any{"subdomain": "z"}) }, http.StatusOK},
		{"purge", func() reply { return f.purge("admin", f.pending) }, http.StatusAccepted},
	} {
		f.changeDuringAWrite(c.what, c.change, c.status)
	}
}

func (f ingressFrontendFixture) changeDuringAWrite(what string, change func() reply, status int) {
	t := f.t
	t.Helper()
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	// The store runs a write again after a deadlock, so this transaction finds one first.
	_, err = tx.Exec(ctx, `SET LOCAL deadlock_timeout = '10ms'`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT FROM deployments WHERE id = $1 FOR UPDATE`, f.mine.UUID)
	require.NoError(t, err)
	done := make(chan reply, 1)
	go func() { done <- change() }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	_, err = tx.Exec(ctx, `SELECT FROM ingress_gateway_groups WHERE id = $1 FOR UPDATE`, f.web)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE ingress_frontends SET state = 'pending' WHERE ingress_gateway_group_id = $1 AND id <> $2`, f.web, uuid.Nil)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	wantStatus(t, what, <-done, status)
}
