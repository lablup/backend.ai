package app_test

import (
	"crypto/rand"
	"crypto/sha256"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

//nolint:paralleltest // replaces the default logger
func TestServerJudgesAppRequestsByAppCookie(t *testing.T) {
	logs := newLogBuffer()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	owner := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	role := seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: ingress.Kind{}.Type(), Perm: rbac.PermissionUpdate},
	}})
	base := startedServerAs(t, pool, bearerAuth{})
	rows := ingressFrontendRows{t: t, pool: pool}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err, sql)
	}
	exec(`UPDATE users SET is_active = true, state = 'ready', email_verified = true WHERE id = $1`, member.UUID())

	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	environment := rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: rows.scan(`INSERT INTO deployments
		(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		VALUES ('d', $1, $2, $3, $4, 'ready', 'ready', now(), 1, now()) RETURNING id`, domain.UUID(), project.UUID(), resourceGroup, owner.UUID())}
	rows.provision(deployment, project)

	const component = "component-token-current"
	web := rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain) VALUES ('web', 'authenticated', 'external', 'web.example.com') RETURNING id`)
	ingressGateway := rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'fake') RETURNING id`, web, environment)
	componentHash := sha256.Sum256([]byte(component))
	exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`, ingressGateway, componentHash[:])
	first, second, third := 8000, 8001, 8002
	a := rows.add(ingressFrontendRow{target: deployment, port: &first, group: web, subdomain: "a", listen: 443, state: "applied"})
	b := rows.add(ingressFrontendRow{target: deployment, port: &second, group: rows.scan(`INSERT INTO ingress_gateway_groups
		(name, purpose, network, wildcard_domain) VALUES ('vpn', 'authenticated', 'internal', 'vpn.example.com') RETURNING id`),
		subdomain: "b", listen: 443, state: "applied"})
	ported := rows.add(ingressFrontendRow{target: deployment, port: &third, group: web, subdomain: "p", listen: 8443, state: "releasing"})

	rows.provisionIngress(a, project)
	rows.provisionIngress(b, project)
	rows.provisionIngress(ported, project)

	// Another address of the ingress of a.
	lan := rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain) VALUES ('lan', 'authenticated', 'internal', 'lan.example.com') RETURNING id`)
	lanGateway := rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'fake') RETURNING id`, lan, environment)
	exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`, lanGateway, componentHash[:])
	rows.address(a, lan, "a2")

	var secrets []string
	secret := func() login.Secret {
		s, err := login.NewSecret(rand.Reader)
		require.NoError(t, err)
		secrets = append(secrets, s.Value)
		return s
	}
	session := secret()
	sessionID := rows.scan(`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '30 days') RETURNING id`,
		member.UUID(), session.Hash)
	type secretsOfLogin struct{ code, state, cookie login.Secret }
	// appLogin adds the login of a frontend and returns its secrets.
	appLogin := func(frontend string) secretsOfLogin {
		code, state, cookie := secret(), secret(), secret()
		exec(`INSERT INTO ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, code_hash, code_expires_at, state_hash, cookie_hash, return_path)
			VALUES ($1, (SELECT ingress_id FROM ingress_frontends WHERE id = $1), $2, $3, now() + interval '1 minute', $4, $5, '/')`, frontend, sessionID, code.Hash, state.Hash, cookie.Hash)
		return secretsOfLogin{code: code, state: state, cookie: cookie}
	}
	onA := appLogin(a)
	code, state, cookie := onA.code, onA.state, onA.cookie
	ofB, ofPorted := appLogin(b).cookie, appLogin(ported).cookie

	const host, origin = "a.web.example.com", "https://a.web.example.com"
	appCookie := ingressfrontend.AppCookieName + "=" + cookie.Value
	stateCookie := ingressfrontend.StateCookieName + "=" + state.Value
	componentOnly, withCookie := gatewayauth.TokenHeader, gatewayauth.TokenHeader+",cookie"
	// request is a same-origin request with the app cookie; headers replace the defaults and an
	// empty value removes one.
	request := func(method string, headers map[string]string) appRequest {
		h := map[string]string{"Cookie": appCookie, "Sec-Fetch-Site": "same-origin"}
		maps.Copy(h, headers)
		maps.DeleteFunc(h, func(_, v string) bool { return v == "" })
		return appRequest{method: method, host: host, path: "/", component: component, headers: h}
	}
	withHost := func(name string, in appRequest) appRequest { in.host = name; return in }
	var bodies []string
	check := func(name string, in appRequest, want appReply) {
		t.Helper()
		got := sendAppRequest(t, base, in)
		require.Equal(t, want.status, got.status, "%s: %s", name, got.body)
		require.Equal(t, want.remove, got.remove, name)
		require.Equal(t, want.cookie, got.cookie, name)
		bodies = append(bodies, got.body)
	}
	allowed := func(name string, in appRequest) { check(name, in, appReply{status: http.StatusOK, remove: withCookie}) }
	refused := func(name string, in appRequest) { check(name, in, appReply{status: http.StatusUnauthorized}) }
	lastUsed := func() time.Time {
		var at *time.Time
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT last_accessed_at FROM login_sessions WHERE id = $1`, sessionID).Scan(&at))
		if at == nil {
			return time.Time{}
		}
		return *at
	}
	setLastUsed := func(ago time.Duration) time.Time {
		exec(`UPDATE login_sessions SET last_accessed_at = $2 WHERE id = $1`, sessionID, time.Now().Add(-ago))
		return lastUsed()
	}

	// A refused request records no use.
	stale := setLastUsed(6 * 24 * time.Hour)
	post := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Origin": "https://else.example.com"}
	refused("a navigating POST of another origin", request(http.MethodPost, post))
	require.Equal(t, stale, lastUsed())
	allowed("the app cookie", request(http.MethodGet, nil))
	require.WithinDuration(t, time.Now(), lastUsed(), time.Minute, "an allowed request records the use")
	recent := setLastUsed(time.Hour)
	allowed("the app cookie again", request(http.MethodPost, nil))
	require.Equal(t, recent, lastUsed(), "a use is not recorded before half of the idle limit")

	others := `theme="a b"; id=1; id=2; q=x,y`
	check("the cookies of the app", request(http.MethodGet, map[string]string{
		"Cookie": `theme="a b"; ` + appCookie + `; id=1; id=2; ` + stateCookie + `; q=x,y`,
	}), appReply{status: http.StatusOK, remove: componentOnly, cookie: others})
	// Another app of the group can set these with a cookie of the shared domain: they are taken off
	// the request and neither authenticate nor count.
	ofAttacker := ingressfrontend.AppCookieName + "=" + appLogin(a).cookie.Value
	for _, tc := range []struct {
		name, value string
		want        appReply
	}{
		{"after a comma", "x=1," + ofAttacker, appReply{status: http.StatusOK, remove: componentOnly, cookie: "x=1"}},
		{"after a Unicode space", "\u2000" + ofAttacker, appReply{status: http.StatusOK, remove: withCookie}},
	} {
		check("an injected cookie "+tc.name, request(http.MethodGet, map[string]string{"Cookie": tc.value + "; " + appCookie}), tc.want)
		refused("only an injected cookie "+tc.name, request(http.MethodGet, map[string]string{"Cookie": tc.value}))
	}
	refused("cookie headers joined with a comma", request(http.MethodGet, map[string]string{"Cookie": "id=1," + appCookie}))
	check("the name in a quoted value", request(http.MethodGet, map[string]string{
		"Cookie": `q="x,` + ingressfrontend.AppCookieName + `=v"; ` + appCookie,
	}), appReply{status: http.StatusOK, remove: componentOnly, cookie: `q="x`})

	// A preflight is not authenticated and still loses the cookies of the login.
	preflight := func(cookies string) appRequest {
		return request(http.MethodOptions, map[string]string{"Cookie": cookies, "Origin": "https://else.example.com", "Access-Control-Request-Method": "PUT"})
	}
	check("a preflight with cookies", preflight("id=1; "+appCookie+"; "+stateCookie),
		appReply{status: http.StatusOK, remove: componentOnly, cookie: "id=1"})
	check("a preflight with the cookies of the login only", preflight(appCookie+"; "+stateCookie),
		appReply{status: http.StatusOK, remove: withCookie})
	invalidToken := request(http.MethodGet, nil)
	invalidToken.authorization = []string{"Bearer " + uuid.Must(uuid.NewV7()).String() + ".unknown"}
	check("an Authorization of the app", invalidToken, appReply{status: http.StatusOK, remove: withCookie})

	token := secret()
	tokenHash := sha256.Sum256([]byte(token.Value))
	exec(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), $2, now() + interval '1 hour')`, a, tokenHash[:])
	var tokenID string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT id::text FROM ingress_access_tokens`).Scan(&tokenID))
	byToken := request(http.MethodPost, map[string]string{"Cookie": "id=1; " + appCookie + "; " + stateCookie, "Sec-Fetch-Site": ""})
	byToken.authorization = []string{"Bearer " + tokenID + "." + token.Value}
	before := setLastUsed(6 * 24 * time.Hour)
	check("an access token with the cookies", byToken,
		appReply{status: http.StatusOK, remove: gatewayauth.TokenHeader + ",authorization", cookie: "id=1"})
	require.Equal(t, before, lastUsed(), "an access token is no use of the login session")

	// On another address of the ingress the token is taken and the cookie of a login on a is not.
	onA2 := func(in appRequest) appRequest {
		in = withHost("a2.lan.example.com", in)
		in.headers["Sec-Fetch-Site"] = "same-origin"
		return in
	}
	check("an access token on another address", onA2(byToken),
		appReply{status: http.StatusOK, remove: gatewayauth.TokenHeader + ",authorization", cookie: "id=1"})
	refused("the app cookie on another address of the ingress", onA2(request(http.MethodGet, nil)))

	for name, headers := range map[string]map[string]string{
		"typed address":                 {"Sec-Fetch-Site": "none"},
		"Origin only":                   {"Sec-Fetch-Site": "", "Origin": origin},
		"a link of another origin":      {"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"},
		"a link of an app of the group": {"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "navigate"},
		"a same-origin WebSocket":       {"Sec-Fetch-Site": "", "Origin": origin, "Upgrade": "websocket", "Connection": "Upgrade"},
	} {
		allowed(name, request(http.MethodGet, headers))
	}
	allowed("Origin of a same-origin POST", request(http.MethodPost, map[string]string{"Origin": origin}))
	check("an address with a port", withHost("p.web.example.com:8443", request(http.MethodGet, map[string]string{
		"Cookie": ingressfrontend.AppCookieName + "=" + ofPorted.Value, "Sec-Fetch-Site": "", "Origin": "https://p.web.example.com:8443",
	})), appReply{status: http.StatusOK, remove: withCookie})

	setLastUsed(6 * 24 * time.Hour)
	unused := lastUsed()
	for name, in := range map[string]appRequest{
		"a same-site fetch":            request(http.MethodGet, map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors"}),
		"a cross-site POST":            request(http.MethodPost, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"}),
		"a WebSocket of another site":  request(http.MethodGet, map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "websocket", "Origin": "https://else.example.com", "Upgrade": "websocket", "Connection": "Upgrade"}),
		"a WebSocket with Origin only": request(http.MethodGet, map[string]string{"Sec-Fetch-Site": "", "Origin": "https://b.web.example.com", "Upgrade": "websocket", "Connection": "Upgrade"}),
		"a foreign Origin":             request(http.MethodPost, map[string]string{"Origin": "https://b.web.example.com"}),
		"an Origin of another port":    request(http.MethodPost, map[string]string{"Sec-Fetch-Site": "", "Origin": origin + ":8443"}),
		"an Origin over http":          request(http.MethodPost, map[string]string{"Sec-Fetch-Site": "", "Origin": "http://" + host}),
		"no source":                    request(http.MethodGet, map[string]string{"Sec-Fetch-Site": ""}),
		"an unknown Sec-Fetch-Site":    request(http.MethodGet, map[string]string{"Sec-Fetch-Site": "other"}),
		"the code as the cookie":       request(http.MethodGet, map[string]string{"Cookie": ingressfrontend.AppCookieName + "=" + code.Value}),
		"the state as the cookie":      request(http.MethodGet, map[string]string{"Cookie": ingressfrontend.AppCookieName + "=" + state.Value}),
		"the cookie of another frontend": request(http.MethodGet, map[string]string{
			"Cookie": ingressfrontend.AppCookieName + "=" + ofB.Value,
		}),
		"two app cookies":           request(http.MethodGet, map[string]string{"Cookie": appCookie + "; " + appCookie}),
		"the state cookie alone":    request(http.MethodGet, map[string]string{"Cookie": stateCookie}),
		"no cookie":                 request(http.MethodGet, map[string]string{"Cookie": ""}),
		"the session token":         request(http.MethodGet, map[string]string{"Cookie": ingressfrontend.AppCookieName + "=" + session.Value}),
		"a value that is no secret": request(http.MethodGet, map[string]string{"Cookie": ingressfrontend.AppCookieName + "=x"}),
	} {
		refused(name, in)
	}
	require.Equal(t, unused, lastUsed(), "a refused request records no use")

	// refusedWhile refuses the request after the change and allows it again after the undo.
	refusedWhile := func(name, change, undo string, id any) {
		t.Helper()
		allowed("before "+name, request(http.MethodGet, nil))
		exec(change, id)
		at := lastUsed()
		refused(name, request(http.MethodGet, nil))
		require.Equal(t, at, lastUsed(), name)
		exec(undo, id)
		allowed("after "+name, request(http.MethodGet, nil))
	}
	refusedWhile("a logout", `UPDATE login_sessions SET status = 'revoked', invalidated_at = now() WHERE id = $1`, `UPDATE login_sessions SET status = 'active', invalidated_at = NULL WHERE id = $1`, sessionID)
	refusedWhile("an expired session", `UPDATE login_sessions SET expires_at = expires_at - interval '60 days' WHERE id = $1`,
		`UPDATE login_sessions SET expires_at = expires_at + interval '60 days' WHERE id = $1`, sessionID)
	refusedWhile("an inactive user", `UPDATE users SET is_active = false WHERE id = $1`, `UPDATE users SET is_active = true WHERE id = $1`, member.UUID())
	refusedWhile("an unverified user", `UPDATE users SET email_verified = false WHERE id = $1`, `UPDATE users SET email_verified = true WHERE id = $1`, member.UUID())

	unusedFor := setLastUsed(7*24*time.Hour + time.Minute)
	refused("a session unused for the idle limit", request(http.MethodGet, nil))
	require.Equal(t, unusedFor, lastUsed())
	setLastUsed(time.Hour)

	exec(`UPDATE ingresses SET desired_state = 'purged'`)
	allowed("an ingress whose deletion is requested", request(http.MethodGet, nil))
	exec(`UPDATE ingresses SET desired_state = NULL`)

	// personal is a request with the personal token of the member and no cookie.
	tokenOfMember := secret()
	ofMemberHash := sha256.Sum256([]byte(tokenOfMember.Value))
	ofMember := rows.scan(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at, user_id)
		VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), $2, now() + interval '1 hour', $3) RETURNING id`, a, ofMemberHash[:], member.UUID())
	personal := request(http.MethodGet, map[string]string{"Cookie": "", "Sec-Fetch-Site": ""})
	personal.authorization = []string{"Bearer " + ofMember.String() + "." + tokenOfMember.Value}
	byPersonal := appReply{status: http.StatusOK, remove: gatewayauth.TokenHeader + ",authorization"}
	check("a personal token with UPDATE", personal, byPersonal)

	// lacks refuses both credentials of the member after the change.
	lacks := func(name, change string) {
		t.Helper()
		exec(change, role.UUID())
		at := setLastUsed(6 * 24 * time.Hour)
		refused("the app cookie "+name, request(http.MethodGet, nil))
		refused("a personal token "+name, personal)
		require.Equal(t, at, lastUsed(), name)
	}
	lacks("with READ of the ingress only", `UPDATE permissions SET permission = 1 WHERE role_id = $1`)
	lacks("with UPDATE of the deployment only", `UPDATE permissions SET permission = 2, entity_type = 'deployment' WHERE role_id = $1`)
	exec(`UPDATE permissions SET entity_type = 'ingress' WHERE role_id = $1`, role.UUID())
	allowed("the app cookie with UPDATE again", request(http.MethodGet, nil))
	check("an access token of no user before the revoke", byToken,
		appReply{status: http.StatusOK, remove: gatewayauth.TokenHeader + ",authorization", cookie: "id=1"})
	lacks("after the revoke", `DELETE FROM role_user_relations WHERE role_id = $1`)
	check("an access token of no user after the revoke", byToken,
		appReply{status: http.StatusOK, remove: gatewayauth.TokenHeader + ",authorization", cookie: "id=1"})

	// The target is deleted: its frontend goes before it, with the logins of the frontend.
	exec(`UPDATE users SET role = 'superadmin' WHERE id = $1`, member.UUID())
	allowed("a superadmin", request(http.MethodGet, nil))
	exec(`DELETE FROM ingress_frontends WHERE id = $1`, a)
	refused("a deleted frontend", request(http.MethodGet, nil))
	// The logins of the frontend went with it and the token stays with the ingress.
	check("the token after the frontend went", onA2(byToken),
		appReply{status: http.StatusOK, remove: gatewayauth.TokenHeader + ",authorization", cookie: "id=1"})

	// A failure of the database is a 5xx, which Envoy refuses.
	exec(`ALTER TABLE ingress_access_logins RENAME TO ingress_access_logins_gone`)
	onPorted := withHost("p.web.example.com:8443", request(http.MethodGet, map[string]string{"Cookie": ingressfrontend.AppCookieName + "=" + ofPorted.Value}))
	failed := sendAppRequest(t, base, onPorted)
	require.Equal(t, http.StatusInternalServerError, failed.status)
	require.Empty(t, failed.remove)
	bodies = append(bodies, failed.body)

	require.Contains(t, logs.String(), "ext_authz")
	for _, value := range secrets {
		require.False(t, strings.Contains(logs.String(), value), "the log has a secret")
		require.False(t, strings.Contains(strings.Join(bodies, ""), value), "a response has a secret")
	}
}
