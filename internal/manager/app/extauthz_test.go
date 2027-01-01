package app_test

import (
	"crypto/sha256"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
)

// appReply is the reply of an ext_authz request.
type appReply struct {
	status               int
	remove, cookie, body string
}

// appRequest is an ext_authz request. Empty fields are not sent.
type appRequest struct {
	method, host, path, component string
	authorization                 []string
	headers                       map[string]string
}

//nolint:paralleltest // replaces the default logger
func TestServerJudgesAppRequestsByAccessToken(t *testing.T) {
	logs := newLogBuffer()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	owner := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	inactive := seed.NewUser(t, pool, seed.User{Domain: domain})
	role := seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member, inactive}, Grants: []seed.Grant{
		{On: ingress.Kind{}.Type(), Perm: rbac.PermissionUpdate},
	}})
	base := startedServerAs(t, pool, bearerAuth{})
	rows := ingressFrontendRows{t: t, pool: pool}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err, sql)
	}

	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	environment := rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: rows.scan(`INSERT INTO deployments
		(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		VALUES ('d', $1, $2, $3, $4, 'ready', 'ready', now(), 1, now()) RETURNING id`, domain.UUID(), project.UUID(), resourceGroup, owner.UUID())}
	rows.provision(deployment, project)

	// group makes an ingress gateway group with its ingress gateway and the component tokens of it.
	group := func(name, purpose string, components ...string) uuid.UUID {
		id := rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain) VALUES ($1::text, $2, 'external', $1::text || '.example.com') RETURNING id`, name, purpose)
		ingressGateway := rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'fake') RETURNING id`, id, environment)
		for _, c := range components {
			hash := sha256.Sum256([]byte(c))
			exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`, ingressGateway, hash[:])
		}
		return id
	}
	const component, rotated, ofOther, ofPublic = "component-token-current", "component-token-rotated", "component-token-of-other", "component-token-of-public"
	web := group("web", "authenticated", component, rotated)
	group("other", "authenticated", ofOther)
	open := group("open", "public", ofPublic)

	port := 8000
	a := rows.add(ingressFrontendRow{target: deployment, port: &port, group: web, subdomain: "a", listen: 443, state: "applied"})
	second := 8001
	b := rows.add(ingressFrontendRow{target: deployment, port: &second, group: group("vpn", "authenticated", component), subdomain: "b", listen: 443, state: "releasing"})
	third := 8002
	c := rows.add(ingressFrontendRow{target: deployment, port: &third, group: open, subdomain: "c", listen: 443, state: "applied"})
	// The frontend a is being changed from old:8443.
	exec(`WITH s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) VALUES ($1, 'old', $2)),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) VALUES ($1, 8443, $2))
		UPDATE ingress_frontends SET previous_ingress_gateway_group_id = $1, previous_subdomain = 'old', previous_port = 8443 WHERE id = $2`, web, a)

	rows.provisionIngress(a, project)
	rows.provisionIngress(b, project)
	rows.provisionIngress(c, project)

	// Two more addresses of the ingress of a: one in an authenticated group and one in a public one.
	rows.address(a, group("lan", "authenticated", component), "a2")
	rows.address(a, open, "a3")

	var secrets []string
	// token adds a token of the ingress of the frontend and returns its Authorization value.
	token := func(frontend string, expires time.Duration, user *entity.UserID) string {
		id := uuid.Must(uuid.NewV7())
		secret := "secret-" + uuid.NewSHA1(id, nil).String()
		secrets = append(secrets, secret)
		hash := sha256.Sum256([]byte(secret))
		var userID *uuid.UUID
		if user != nil {
			u := user.UUID()
			userID = &u
		}
		exec(`INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at, user_id) VALUES ($1, (SELECT ingress_id FROM ingress_frontends WHERE id = $2), $3, $4, $5)`,
			id, frontend, hash[:], time.Now().Add(expires), userID)
		return "Bearer " + id.String() + "." + secret
	}
	valid, ofB, ofC := token(a, time.Hour, nil), token(b, time.Hour, nil), token(c, time.Hour, nil)
	expired, purged := token(a, -time.Second, nil), token(a, time.Hour, nil)
	personal, ofInactive := token(a, time.Hour, &member), token(a, time.Hour, &inactive)
	exec(`UPDATE users SET is_active = false WHERE id = $1`, inactive.UUID())
	const jwt, unmoved = "header.payload.signature", "header.payload.unmoved"
	jwtHash := sha256.Sum256([]byte(jwt))
	exec(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), $2, now() + interval '1 hour')`, a, jwtHash[:])
	secrets = append(secrets, jwt, unmoved, component, rotated, ofOther, ofPublic)

	do := func(in appRequest) appReply {
		t.Helper()
		return sendAppRequest(t, base, in)
	}

	const host = "a.web.example.com"
	both, componentOnly := gatewayauth.TokenHeader+",authorization", gatewayauth.TokenHeader
	request := func(edit func(*appRequest)) appRequest {
		in := appRequest{host: host, path: "/", component: component, authorization: []string{valid}}
		if edit != nil {
			edit(&in)
		}
		return in
	}
	auth := func(values ...string) appRequest {
		return request(func(in *appRequest) { in.authorization = values })
	}
	preflight := map[string]string{"Origin": "https://else.example.com", "Access-Control-Request-Method": "PUT"}
	var bodies []string
	check := func(name string, in appRequest, status int, remove string) {
		t.Helper()
		got := do(in)
		require.Equal(t, status, got.status, "%s: %s", name, got.body)
		require.Equal(t, remove, got.remove, name)
		bodies = append(bodies, got.body)
	}
	allowed := func(name string, in appRequest) { check(name, in, http.StatusOK, both) }
	refused := func(name string, in appRequest) { check(name, in, http.StatusUnauthorized, "") }

	allowed("a token of the ingress", request(nil))
	allowed("another address of the ingress", request(func(in *appRequest) { in.host = "a2.lan.example.com" }))
	for _, method := range []string{http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		allowed(method, request(func(in *appRequest) { in.method = method }))
	}
	for _, path := range []string{"", "//x//y", "/../api/v2/users", "/a%2F%2Fb", "/app-secret-path?token=app-secret"} {
		allowed("path "+path, request(func(in *appRequest) { in.path = path }))
	}
	allowed("host in capitals with the port", request(func(in *appRequest) { in.host = "A.WEB.example.com:443" }))
	allowed("the previous name and port", request(func(in *appRequest) { in.host = "old.web.example.com:8443" }))
	allowed("the previous component token", request(func(in *appRequest) { in.component = rotated }))
	allowed("a releasing frontend", request(func(in *appRequest) { in.host, in.authorization = "b.vpn.example.com", []string{ofB} }))
	allowed("a moved JWT", auth("Bearer "+jwt))
	allowed("a moved JWT with BackendAI", auth("BackendAI "+jwt))
	allowed("a personal token", auth(personal))

	refused("a token of another ingress", request(func(in *appRequest) { in.path, in.authorization = "/app-secret-path", []string{ofB} }))
	refused("an expired token", auth(expired))
	allowed("a token before its purge", auth(purged))
	exec(`DELETE FROM ingress_access_tokens WHERE id = $1`, strings.TrimPrefix(purged, "Bearer ")[:36])
	refused("a purged token", auth(purged))
	refused("the secret of another row", auth(valid[:len("Bearer ")+36]+ofB[len("Bearer ")+36:]))
	refused("a JWT that was not moved", auth("Bearer "+unmoved))
	refused("the secret with no row id", auth("Bearer "+valid[len("Bearer ")+37:]))
	refused("a frontend of a public group", request(func(in *appRequest) {
		in.host, in.component, in.authorization = "c.open.example.com", ofPublic, []string{ofC}
	}))
	refused("an address of the ingress in a public group", request(func(in *appRequest) {
		in.host, in.component = "a3.open.example.com", ofPublic
	}))
	refused("an expired token on another address", request(func(in *appRequest) {
		in.host, in.authorization = "a2.lan.example.com", []string{expired}
	}))
	refused("a purged token on another address", request(func(in *appRequest) {
		in.host, in.authorization = "a2.lan.example.com", []string{purged}
	}))
	refused("no Authorization", auth())
	refused("an empty Authorization", auth(""))
	refused("two Authorization headers", auth(valid, valid))
	refused("the token of an inactive user", auth(ofInactive))
	refused("an unknown host", request(func(in *appRequest) { in.host = "c.web.example.com" }))
	refused("an unknown port", request(func(in *appRequest) { in.host = host + ":9443" }))
	refused("no component token", request(func(in *appRequest) { in.component = "" }))
	refused("a wrong component token", request(func(in *appRequest) { in.component = "from-the-client" }))
	refused("the component token of another ingress gateway", request(func(in *appRequest) { in.component = ofOther }))
	// A personal token takes the UPDATE of the ingress; a token of no user takes no permission.
	exec(`UPDATE ingresses SET desired_state = 'purged'`)
	allowed("a personal token of an ingress whose deletion is requested", auth(personal))
	exec(`UPDATE ingresses SET desired_state = NULL`)
	exec(`UPDATE permissions SET permission = 1 WHERE role_id = $1`, role.UUID())
	refused("the token of a user with READ of the ingress only", auth(personal))
	allowed("a token of no user with READ only", auth(valid))
	exec(`UPDATE permissions SET permission = 2, entity_type = 'deployment' WHERE role_id = $1`, role.UUID())
	refused("the token of a user with UPDATE of the deployment only", auth(personal))
	exec(`UPDATE permissions SET entity_type = 'ingress' WHERE role_id = $1`, role.UUID())
	allowed("the personal token with UPDATE again", auth(personal))
	exec(`ALTER TABLE permissions RENAME TO permissions_gone`)
	unread := do(auth(personal))
	require.Equal(t, http.StatusInternalServerError, unread.status, "a failure of the permission read")
	require.Empty(t, unread.remove)
	bodies = append(bodies, unread.body)
	exec(`ALTER TABLE permissions_gone RENAME TO permissions`)
	exec(`DELETE FROM role_user_relations WHERE role_id = $1`, role.UUID())
	refused("the token of a user after the revoke", auth(personal))
	allowed("a token of no user after the revoke", auth(valid))

	options := func(headers map[string]string, edit func(*appRequest)) appRequest {
		return request(func(in *appRequest) {
			in.method, in.headers, in.authorization = http.MethodOptions, headers, nil
			if edit != nil {
				edit(in)
			}
		})
	}
	check("a preflight", options(preflight, nil), http.StatusOK, componentOnly)
	check("a preflight with a credential", options(preflight, func(in *appRequest) { in.authorization = []string{"Bearer x"} }), http.StatusOK, componentOnly)
	refused("OPTIONS with no Origin", options(map[string]string{"Access-Control-Request-Method": "PUT"}, nil))
	refused("OPTIONS with no requested method", options(map[string]string{"Origin": "https://else.example.com"}, nil))
	refused("GET with the preflight headers", options(preflight, func(in *appRequest) { in.method = http.MethodGet }))
	refused("a preflight with no component token", options(preflight, func(in *appRequest) { in.component = "" }))
	refused("a preflight of an unknown host", options(preflight, func(in *appRequest) { in.host = "c.web.example.com" }))

	// With every address released and removed, the ingress and its tokens stay, and an address added
	// again to the same app takes them.
	ingressOfA := rows.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, a)
	exec(`UPDATE ingress_gateway_groups SET https_ports = '{443}' WHERE id = $1`, web)
	exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		VALUES ($1, 'domain', $2), ($1, 'project', $3)`, web, domain.UUID(), project.UUID())
	writer, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	require.NoError(t, err)
	released, err := workerreleasedfrontend.New(pool, noWake{})
	require.NoError(t, err)
	exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE ingress_id = $1`, ingressOfA)
	of, err := pool.Query(t.Context(), `SELECT id FROM ingress_frontends WHERE ingress_id = $1`, ingressOfA)
	require.NoError(t, err)
	ids, err := pgx.CollectRows(of, pgx.RowTo[ingressid.FrontendID])
	require.NoError(t, err)
	for _, id := range ids {
		require.NoError(t, released.Remove(t.Context(), id))
	}
	refused("a token of an ingress with no address", request(nil))
	name := "a"
	require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		_, err := writer.Create(t.Context(), tx, ingressclaim.Input{
			Target: deployment, TargetPort: &port, Group: entity.RuntimeID{Type: "ingress_gateway_group", UUID: web},
			Protocol: ingressclaim.ProtocolHTTP, Subdomain: &name,
		})
		return err
	}))
	allowed("a token after its address is added again", request(nil))

	// The path is bounded: a longer name is not the check.
	res, err := http.Get(base + gatewayauth.AuthPath + "foo")
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusNotFound, res.StatusCode)

	// A failure of the database is a 5xx, which Envoy refuses.
	exec(`ALTER TABLE ingress_access_tokens RENAME TO ingress_access_tokens_gone`)
	failed := do(request(nil))
	require.Equal(t, http.StatusInternalServerError, failed.status)
	require.Empty(t, failed.remove)
	bodies = append(bodies, failed.body)

	require.Contains(t, logs.String(), "ext_authz")
	require.NotContains(t, logs.String(), "app-secret")
	for _, secret := range secrets {
		require.False(t, strings.Contains(logs.String(), secret), "the log has a token")
		require.False(t, strings.Contains(strings.Join(bodies, ""), secret), "a response has a token")
	}
}

// noWake marks no Machine.
type noWake struct{}

func (noWake) Notify(entity.Type) {}

// address adds another address of the ingress of the frontend of, in group, and returns its id.
func (r ingressFrontendRows) address(of string, group uuid.UUID, subdomain string) string {
	r.t.Helper()
	var id string
	require.NoError(r.t, r.pool.QueryRow(r.t.Context(), `WITH f AS (
			INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state)
			SELECT ingress_id, $2, $3, 443, 'applied' FROM ingress_frontends WHERE id = $1 RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT $2, $3, id FROM f),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT $2, 443, id FROM f)
		SELECT id::text FROM f`, of, group, subdomain).Scan(&id))
	return id
}

// sendAppRequest sends the ext_authz request in to the server at base.
func sendAppRequest(t *testing.T, base string, in appRequest) appReply {
	t.Helper()
	if in.method == "" {
		in.method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(t.Context(), in.method, base, nil)
	require.NoError(t, err)
	// Opaque sends the path as it is written.
	req.URL.Opaque = gatewayauth.AuthPath + in.path
	req.Host = in.host
	if in.component != "" {
		req.Header.Set(gatewayauth.TokenHeader, in.component)
	}
	for _, v := range in.authorization {
		req.Header.Add("Authorization", v)
	}
	for k, v := range in.headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return appReply{
		status: res.StatusCode, remove: res.Header.Get("x-envoy-auth-headers-to-remove"),
		cookie: res.Header.Get("Cookie"), body: string(body),
	}
}
