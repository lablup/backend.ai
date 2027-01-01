package app_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
)

const purgeIngressMutation = `mutation($id: UUID!) { purgeIngress(id: $id) { entityId frontends { state } } }`

type unwokenMachine struct{}

func (unwokenMachine) Notify(entity.Type) {}

func (f *accessTokenFixture) purgeREST(user, ingressID string) answer {
	f.t.Helper()
	return f.rest(user, http.MethodPost, "ingresses/"+ingressID+"/purge", "")
}

func (f *accessTokenFixture) purgeGQL(user, ingressID string) answer {
	f.t.Helper()
	return f.gql(user, purgeIngressMutation, map[string]any{"id": ingressID})
}

// closeAddresses does what the worker does once it has deleted the routes of the released
// frontends of the ingress.
func (f *accessTokenFixture) closeAddresses(ingressID string) {
	f.t.Helper()
	worker, err := workerreleasedfrontend.New(f.rows.pool, unwokenMachine{})
	require.NoError(f.t, err)
	rows, err := f.rows.pool.Query(f.t.Context(), `SELECT id FROM ingress_frontends WHERE ingress_id = $1 AND state = 'releasing'`, ingressID)
	require.NoError(f.t, err)
	var released []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		require.NoError(f.t, rows.Scan(&id))
		released = append(released, id)
	}
	require.NoError(f.t, rows.Err())
	require.NotEmpty(f.t, released)
	for _, id := range released {
		require.NoError(f.t, worker.Remove(requestctx.WithActor(f.t.Context(), requestctx.WorkerActor()), entity.NewFieldID[ingressfrontendid.Kind](id)))
	}
}

// remains is the rows left of an ingress: itself, its backend, frontends, tokens, logins and
// shares, and its node in the permission graph.
func (f *accessTokenFixture) remains(ingressID string) map[string]int {
	f.t.Helper()
	out := map[string]int{}
	for name, query := range map[string]string{
		"ingress":  `SELECT count(*) FROM ingresses WHERE id = $1`,
		"backend":  `SELECT count(*) FROM ingress_backends WHERE ingress_id = $1`,
		"frontend": `SELECT count(*) FROM ingress_frontends WHERE ingress_id = $1`,
		"token":    `SELECT count(*) FROM ingress_access_tokens WHERE ingress_id = $1`,
		"login":    `SELECT count(*) FROM ingress_access_logins WHERE ingress_id = $1`,
		"share":    `SELECT count(*) FROM entity_shares WHERE target_entity_type = 'ingress' AND target_entity_id = $1`,
		"node":     `SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress' AND entity_id = $1`,
	} {
		var n int
		require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), query, ingressID).Scan(&n), name)
		if n > 0 {
			out[name] = n
		}
	}
	return out
}

func (f *accessTokenFixture) frontendStates(ingressID string) string {
	f.t.Helper()
	var states string
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT COALESCE(string_agg(state, ',' ORDER BY id), '') || ':' ||
		COALESCE((SELECT desired_state FROM ingresses WHERE id = $1), '') FROM ingress_frontends WHERE ingress_id = $1`, ingressID).Scan(&states))
	return states
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerPurgesAnIngressOnceItsAddressesAreClosed(t *testing.T) {
	f := newAccessTokenFixture(t)
	f.newUser("sharee")
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: f.users["sharee"].Runtime(), Users: []entity.UserID{f.users["sharee"]},
		Grants: []seed.Grant{{On: entity.UserKind{}.Type(), Perm: rbac.PermissionRead}}})
	for _, c := range []struct {
		api, ingress string
		purge        func(user, ingressID string) answer
	}{
		{"REST", f.deployment, f.purgeREST},
		{"GraphQL", f.session, f.purgeGQL},
	} {
		f.shareIngress(c.ingress, `{"user_id":"`+f.users["sharee"].String()+`"}`)
		require.Contains(t, f.receivedNames("sharee").rest, c.ingress, c.api)

		// A repeated request succeeds like the first.
		for range 2 {
			got := c.purge("admin", c.ingress)
			require.Empty(t, got.code, c.api)
			require.Len(t, got.data["frontends"], 1, c.api)
			require.Equal(t, "releasing:purged", f.frontendStates(c.ingress), c.api)
		}
		if c.api == "REST" {
			require.Equal(t, http.StatusAccepted, c.purge("admin", c.ingress).status)
		}
		read := f.rest("admin", http.MethodGet, "ingresses/"+c.ingress, "")
		require.Equal(t, http.StatusOK, read.status)
		require.Equal(t, "releasing", read.data["frontends"].([]any)[0].(map[string]any)["state"], c.api)

		f.closeAddresses(c.ingress)
		require.Equal(t, http.StatusNotFound, f.rest("admin", http.MethodGet, "ingresses/"+c.ingress, "").status, c.api)
		require.Empty(t, f.remains(c.ingress), c.api)
		shares := f.receivedNames("sharee")
		require.NotContains(t, shares.rest, c.ingress, c.api)
		require.NotContains(t, shares.gql, c.ingress, c.api)

		// One request and one completion are recorded.
		var history int
		require.NoError(t, f.rows.pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_id = $1`, c.ingress).Scan(&history))
		require.Equal(t, 2, history, c.api)
	}
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerPurgesAnIngressWithNoAddressAtOnce(t *testing.T) {
	f := newAccessTokenFixture(t)
	f.newUser("sharee")
	for _, c := range []struct {
		api   string
		purge func(user, ingressID string) answer
	}{
		{"REST", f.purgeREST},
		{"GraphQL", f.purgeGQL},
	} {
		of := f.addressless
		if c.api == "GraphQL" {
			of = f.session
			f.exec(`DELETE FROM ingress_frontends WHERE ingress_id = $1`, of)
		}
		f.shareIngress(of, `{"user_id":"`+f.users["sharee"].String()+`"}`)
		issued, _ := f.issue("admin", of, "")
		require.Equal(t, http.StatusCreated, issued.status, "code %q", issued.code)
		left := f.remains(of)
		for _, name := range []string{"ingress", "backend", "token", "share", "node"} {
			require.Positive(t, left[name], "%s: %s", c.api, name)
		}

		got := c.purge("admin", of)
		require.Empty(t, got.code, c.api)
		require.Empty(t, got.data["frontends"], c.api)
		require.Empty(t, f.remains(of), c.api)
		// The second request names no ingress.
		require.Equal(t, http.StatusNotFound, f.purgeREST("admin", of).status, c.api)
		require.Equal(t, "ingress_purge_not-found", f.purgeGQL("admin", of).code, c.api)
	}
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerDecidesThePurgeOfAnIngressByItsPermission(t *testing.T) {
	f := &addressCallers{accessTokenFixture: newAccessTokenFixture(t)}
	f.domain = f.rows.scan(`SELECT domain_id FROM users WHERE id = $1`, f.admin.UUID())
	grantsOf := func(perms ...rbac.Permission) []seed.Grant {
		out := []seed.Grant{{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead}}
		for _, perm := range perms {
			out = append(out, seed.Grant{On: ingress.Kind{}.Type(), Perm: perm})
		}
		return out
	}
	owner := seed.NewUser(t, f.rows.pool, seed.User{Domain: entity.NewID[entity.DomainKind](f.domain)})
	f.users["owner"], f.auth["owner"] = owner, requestctx.ActorUser{ID: owner, Role: rbac.User}
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: owner.Runtime(), Users: []entity.UserID{owner},
		Grants: grantsOf(rbac.PermissionRead, rbac.PermissionUpdate)})
	f.user("deleter", f.project.Runtime(), grantsOf(rbac.PermissionRead, rbac.PermissionHardDelete)...)

	const (
		allowed   = http.StatusAccepted
		forbidden = http.StatusForbidden
	)
	// editor holds the READ and the UPDATE of the ingresses, reader and monitor the READ alone,
	// targeter every permission on the targets and outsider none.
	table := []struct {
		caller string
		want   int
	}{
		{"admin", allowed}, {"deleter", allowed}, {"editor", forbidden}, {"reader", forbidden}, {"monitor", forbidden},
		{"targeter", forbidden}, {"outsider", forbidden},
	}
	missing := uuid.Must(uuid.NewV7()).String()
	for _, c := range table {
		byRest, byGQL := f.ingressOfOwner(), f.ingressOfOwner()
		rest, gql := f.purgeREST(c.caller, byRest), f.purgeGQL(c.caller, byGQL)
		noneRest, noneGQL := f.purgeREST(c.caller, missing), f.purgeGQL(c.caller, missing)
		if c.want == allowed {
			require.Equal(t, allowed, rest.status, "%s: code %q", c.caller, rest.code)
			require.Empty(t, gql.code, c.caller)
			require.Empty(t, f.remains(byRest), c.caller)
			require.Empty(t, f.remains(byGQL), c.caller)
			continue
		}
		require.Equal(t, c.want, rest.status, "%s: code %q", c.caller, rest.code)
		require.Equal(t, rest.code, gql.code, c.caller)
		require.Equal(t, 1, f.remains(byRest)["ingress"], c.caller)
		require.Equal(t, 1, f.remains(byGQL)["ingress"], c.caller)
		require.Equal(t, rest.status, noneRest.status, "%s: missing id", c.caller)
		require.Equal(t, rest.code, noneRest.code, "%s: missing id", c.caller)
		require.Equal(t, gql.code, noneGQL.code, "%s: missing id", c.caller)
	}
	require.Equal(t, http.StatusNotFound, f.purgeREST("admin", missing).status)
	require.Equal(t, "ingress_purge_not-found", f.purgeGQL("admin", missing).code)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerRefusesThePurgeOfAnIngressWhoseTokenADependencyUses(t *testing.T) {
	f := newAccessTokenFixture(t)
	f.insert(f.deployment, nil, true)
	for _, got := range []answer{f.purgeREST("admin", f.deployment), f.purgeGQL("admin", f.deployment)} {
		require.Equal(t, "ingress_purge_conflict", got.code)
	}
	require.Equal(t, "applied:", f.frontendStates(f.deployment))
	require.Equal(t, 1, f.remains(f.deployment)["token"])

	// The end of the deployment deletes the ingress and the token.
	dep, _ := f.targetOf(f.deployment)
	ended := f.rest("admin", http.MethodPost, "deployments/"+dep+"/terminate", "")
	require.Equal(t, http.StatusAccepted, ended.status, "code %q", ended.code)
	f.closeAddresses(f.deployment)
	require.Empty(t, f.remains(f.deployment))
}

// TestAPurgeOfAnIngressAndAnAddOrAnIssueAtOnceLeaveNothingBehind sends the delete of an ingress
// with no address together with an add of an address and with an issue of a token.
//
//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestAPurgeOfAnIngressAndAnAddOrAnIssueAtOnceLeaveNothingBehind(t *testing.T) {
	f := &addressCallers{accessTokenFixture: newAccessTokenFixture(t)}
	f.domain = f.rows.scan(`SELECT domain_id FROM users WHERE id = $1`, f.admin.UUID())
	f.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		VALUES ($1, 'domain', $2) ON CONFLICT DO NOTHING`, f.group, f.domain)
	owner := seed.NewUser(t, f.rows.pool, seed.User{Domain: entity.NewID[entity.DomainKind](f.domain)})
	f.users["owner"], f.auth["owner"] = owner, requestctx.ActorUser{ID: owner, Role: rbac.User}

	// post sends without keeping the answer in the fixture, which two goroutines may not write.
	post := func(path, body string) answer {
		r := as(t, "admin").do(http.MethodPost, f.base+"/v2/"+path, body)
		code, _ := r.body["error_code"].(string)
		return answer{status: r.status, code: code}
	}
	other := map[string]func(ingressID string) answer{
		"add": func(id string) answer {
			return post("ingresses/"+id+"/ingress-frontends", `{"ingress_gateway_group_id":"`+f.group.String()+`"}`)
		},
		"issue": func(id string) answer { return post("ingresses/"+id+"/access-tokens", `{}`) },
	}
	for name, send := range other {
		for i := range 5 {
			of := f.ingressOfOwner()
			label := name + " " + strconv.Itoa(i)
			// The row lock of the deployment holds both requests until they have started.
			ctx := t.Context()
			tx, err := f.rows.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(context.Background()) }()
			_, err = tx.Exec(ctx, `SELECT FROM deployments WHERE id = (SELECT entity_id FROM ingresses WHERE id = $1) FOR UPDATE`, of)
			require.NoError(t, err)
			purged, sent := make(chan answer, 1), make(chan answer, 1)
			go func() { purged <- post("ingresses/"+of+"/purge", "") }()
			go func() { sent <- send(of) }()
			require.Eventually(t, func() bool {
				var waiting int
				err := f.rows.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
				return err == nil && waiting == 2
			}, 10*time.Second, 10*time.Millisecond, label)
			require.NoError(t, tx.Commit(ctx))

			first, second := <-purged, <-sent
			require.Equal(t, http.StatusAccepted, first.status, "%s: purge, code %q", label, first.code)
			require.Less(t, second.status, http.StatusInternalServerError, "%s: code %q", label, second.code)
			left := f.remains(of)
			if left["ingress"] == 0 {
				require.Empty(t, left, label)
				continue
			}
			// The add came first: its address is released with the ingress.
			require.Equal(t, "add", name, label)
			require.Equal(t, "releasing:purged", f.frontendStates(of), label)
		}
	}
}
