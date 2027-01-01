package app_test

import (
	"crypto/rand"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
)

//nolint:paralleltest // replaces the default logger
func TestServerSendsAppBrowsersThroughTheLoginCheck(t *testing.T) {
	logs := newLogBuffer()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	owner := seed.NewUser(t, pool, seed.User{Domain: domain})
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err, sql)
	}
	// user is an active user with the permission on the entity type in the project.
	user := func(on entity.Type, permission rbac.Permission) entity.UserID {
		id := seed.NewUser(t, pool, seed.User{Domain: domain})
		seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{id}, Grants: []seed.Grant{{On: on, Perm: permission}}})
		exec(`UPDATE users SET is_active = true, state = 'ready', email_verified = true WHERE id = $1`, id.UUID())
		return id
	}
	member := user(ingress.Kind{}.Type(), rbac.PermissionUpdate)
	reader := user(ingress.Kind{}.Type(), rbac.PermissionRead)
	ofTarget := user(entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)

	const public, webUI = "https://api.example.com", "https://webui.example.com"
	base := startedServerWith(t, pool, app.Options{PublicURL: public, TrustedOrigins: []string{webUI}})
	rows := ingressFrontendRows{t: t, pool: pool}

	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	environment := rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: rows.scan(`INSERT INTO deployments
		(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		VALUES ('d', $1, $2, $3, $4, 'ready', 'ready', now(), 1, now()) RETURNING id`, domain.UUID(), project.UUID(), resourceGroup, owner.UUID())}
	rows.provision(deployment, project)
	const component = "component-token-current"
	group := func(name, purpose string) uuid.UUID {
		id := rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain) VALUES ($1::text, $2, 'external', $1::text || '.example.com') RETURNING id`, name, purpose)
		ingressGateway := rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'fake') RETURNING id`, id, environment)
		exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, sha256($2::bytea))`, ingressGateway, []byte(component))
		return id
	}
	web := group("web", "authenticated")
	first, second, third := 8000, 8001, 8002
	a := rows.add(ingressFrontendRow{target: deployment, port: &first, group: web, subdomain: "a", listen: 443, state: "applied"})
	b := rows.add(ingressFrontendRow{target: deployment, port: &second, group: web, subdomain: "p", listen: 8443, state: "applied"})
	c := rows.add(ingressFrontendRow{target: deployment, port: &third, group: group("open", "public"), subdomain: "c", listen: 443, state: "applied"})
	rows.provisionIngress(a, project)
	rows.provisionIngress(b, project)
	rows.provisionIngress(c, project)

	var secrets []string
	secret := func() login.Secret {
		s, err := login.NewSecret(rand.Reader)
		require.NoError(t, err)
		secrets = append(secrets, s.Value)
		return s
	}
	type session struct {
		id     uuid.UUID
		secret string
	}
	signIn := func(of entity.UserID) session {
		s := secret()
		return session{secret: s.Value, id: rows.scan(`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '30 days') RETURNING id`, of.UUID(), s.Hash)}
	}
	ofMember, ofReader, ofTargetOnly := signIn(member), signIn(reader), signIn(ofTarget)
	loggedOut := signIn(member)
	exec(`UPDATE login_sessions SET status = 'revoked', invalidated_at = now() WHERE id = $1`, loggedOut.id)

	// page is a page request of an app without a credential.
	page := func(host, path string) appRequest {
		return appRequest{host: host, path: path, component: component, headers: map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none"}}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	type reply struct {
		status           int
		location         *url.URL
		setCookie        []*http.Cookie
		header           http.Header
		body, rawAddress string
	}
	var bodies []string
	send := func(req *http.Request) reply {
		t.Helper()
		res, err := client.Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		bodies = append(bodies, string(body))
		out := reply{status: res.StatusCode, setCookie: res.Cookies(), header: res.Header, body: string(body), rawAddress: res.Header.Get("Location")}
		if out.rawAddress != "" {
			out.location, err = url.Parse(out.rawAddress)
			require.NoError(t, err)
		}
		return out
	}
	// app sends the ext_authz request in and returns the answer.
	appReplyOf := func(in appRequest) reply {
		t.Helper()
		if in.method == "" {
			in.method = http.MethodGet
		}
		req, err := http.NewRequestWithContext(t.Context(), in.method, base, nil)
		require.NoError(t, err)
		req.URL.Opaque = "/ext-authz" + in.path
		req.Host = in.host
		req.Header.Set("X-Backendai-Component-Token", in.component)
		for k, v := range in.headers {
			req.Header.Set(k, v)
		}
		return send(req)
	}
	// open opens the login check with the query and the session.
	open := func(method, query string, s *session, changes ...func(http.Header)) reply {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, base+"/api/v2/auth/app-login?"+query, nil)
		require.NoError(t, err)
		// A browser that follows a link of another site sends the Lax cookie.
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		if s != nil {
			req.AddCookie(&http.Cookie{Name: "bai_session", Value: s.secret})
		}
		for _, change := range changes {
			change(req.Header)
		}
		return send(req)
	}
	logins := func() int {
		var n int
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_access_logins`).Scan(&n))
		return n
	}

	// A page GET with nothing that allows it goes to the login check with a new state cookie.
	sent := appReplyOf(page("a.web.example.com", "/lab/tree?x=1&y=%2F"))
	require.Equal(t, http.StatusFound, sent.status, sent.body)
	require.Equal(t, public+"/api/v2/auth/app-login", sent.location.Scheme+"://"+sent.location.Host+sent.location.Path)
	require.Equal(t, "no-store", sent.header.Get("Cache-Control"))
	require.Equal(t, "no-referrer", sent.header.Get("Referrer-Policy"))
	require.Len(t, sent.setCookie, 1)
	state := sent.setCookie[0]
	secrets = append(secrets, state.Value)
	require.Equal(t, ingressfrontend.StateCookieName, state.Name)
	require.Equal(t, "/", state.Path)
	require.Empty(t, state.Domain)
	require.True(t, state.Secure && state.HttpOnly)
	require.Equal(t, http.SameSiteLaxMode, state.SameSite)
	_, isSecret := login.HashSecret(state.Value)
	require.True(t, isSecret)
	query := sent.location.Query()
	require.Equal(t, url.Values{"host": {"a.web.example.com"}, "state": {state.Value}, "path": {"/lab/tree?x=1&y=%2F"}}, query)
	require.Zero(t, logins(), "a redirect writes nothing")

	for name, tc := range map[string]struct{ host, path, wantHost, wantPath string }{
		"an address with a port": {"p.web.example.com:8443", "/", "p.web.example.com:8443", "/"},
		"the host in upper case": {"A.WEB.example.com:443", "/", "a.web.example.com", "/"},
		"a path of another host": {"a.web.example.com", "//evil.example.com/x", "a.web.example.com", "/"},
		"a backslash path":       {"a.web.example.com", `/\evil.example.com`, "a.web.example.com", "/%5Cevil.example.com"},
		"a too long path":        {"a.web.example.com", "/" + strings.Repeat("a", 3000), "a.web.example.com", "/"},
		"an encoded slash":       {"a.web.example.com", "/%2F%2Fevil.example.com", "a.web.example.com", "/%2F%2Fevil.example.com"},
	} {
		got := appReplyOf(page(tc.host, tc.path))
		require.Equal(t, http.StatusFound, got.status, name)
		require.Equal(t, tc.wantHost, got.location.Query().Get("host"), name)
		require.Equal(t, tc.wantPath, got.location.Query().Get("path"), name)
		secrets = append(secrets, got.location.Query().Get("state"))
	}

	refused := func(name string, in appRequest) {
		t.Helper()
		got := appReplyOf(in)
		require.Equal(t, http.StatusUnauthorized, got.status, name)
		require.Empty(t, got.rawAddress, name)
		require.Empty(t, got.setCookie, name)
	}
	post := page("a.web.example.com", "/")
	post.method = http.MethodPost
	refused("a POST", post)
	webSocket := page("a.web.example.com", "/")
	webSocket.headers = map[string]string{"Sec-Fetch-Mode": "websocket", "Upgrade": "websocket", "Connection": "Upgrade", "Origin": "https://a.web.example.com"}
	refused("a WebSocket upgrade", webSocket)
	fetch := page("a.web.example.com", "/")
	fetch.headers = map[string]string{"Sec-Fetch-Mode": "cors"}
	refused("a fetch", fetch)
	program := page("a.web.example.com", "/")
	program.headers = nil
	refused("a program", program)
	refused("the callback", page("a.web.example.com", "/.backendai/callback?code=x&state=y"))
	refused("an unknown host", page("z.web.example.com", "/"))
	refused("a host of another domain", page("a.web.example.com.evil.com", "/"))
	refused("a public frontend", page("c.open.example.com", "/"))
	noComponent := page("a.web.example.com", "/")
	noComponent.component = "not-the-component-token"
	refused("an unknown component token", noComponent)

	// The login check of the address the redirect names, with the session of the browser.
	target := sent.location.RawQuery
	before := time.Now()
	got := open(http.MethodGet, target, &ofMember)
	require.Equal(t, http.StatusFound, got.status, got.body)
	require.Equal(t, "https://a.web.example.com/.backendai/callback", got.location.Scheme+"://"+got.location.Host+got.location.Path)
	require.Equal(t, state.Value, got.location.Query().Get("state"))
	require.Equal(t, "no-store", got.header.Get("Cache-Control"))
	require.Equal(t, "no-referrer", got.header.Get("Referrer-Policy"))
	require.Empty(t, got.body)
	code := got.location.Query().Get("code")
	secrets = append(secrets, code)
	codeHash, ok := login.HashSecret(code)
	require.True(t, ok)
	stateHash, ok := login.HashSecret(state.Value)
	require.True(t, ok)
	var (
		rowFrontend, rowSession, rowPath string
		rowCode, rowState, rowCookie     []byte
		expires                          time.Time
	)
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT ingress_frontend_id::text, login_session_id::text, return_path, code_hash, state_hash, cookie_hash, code_expires_at FROM ingress_access_logins`).
		Scan(&rowFrontend, &rowSession, &rowPath, &rowCode, &rowState, &rowCookie, &expires))
	require.Equal(t, a, rowFrontend)
	require.Equal(t, ofMember.id.String(), rowSession)
	require.Equal(t, "/lab/tree?x=1&y=%2F", rowPath)
	require.Equal(t, codeHash, rowCode)
	require.Equal(t, stateHash, rowState)
	require.Nil(t, rowCookie)
	require.WithinDuration(t, before.Add(ingressfrontend.CodeLifetime), expires, 10*time.Second)
	// The code is not the app cookie.
	asCookie := page("a.web.example.com", "/")
	asCookie.method = http.MethodPost
	asCookie.headers = map[string]string{"Cookie": ingressfrontend.AppCookieName + "=" + code, "Sec-Fetch-Site": "same-origin"}
	refused("the code as the app cookie", asCookie)

	// A browser that is not logged in goes to the WebUI with the address of the login check.
	for name, s := range map[string]*session{"no cookie": nil, "a logged out session": &loggedOut, "an unknown session": {secret: secret().Value}} {
		got := open(http.MethodGet, target+"&extra=1", s)
		require.Equal(t, http.StatusFound, got.status, name)
		require.Equal(t, webUI+"/", got.location.Scheme+"://"+got.location.Host+got.location.Path, name)
		require.Len(t, got.location.Query(), 1, name)
		require.Equal(t, public+"/api/v2/auth/app-login?"+target, got.location.Query().Get("redirect_to"), name)
	}
	require.Equal(t, 1, logins())

	// check changes one value of the query of the login check.
	check := func(name string, values ...string) string {
		q, err := url.ParseQuery(target)
		require.NoError(t, err)
		q[name] = values
		return q.Encode()
	}
	for name, tc := range map[string]struct {
		query   string
		session *session
		method  string
		status  int
	}{
		"READ of the ingress only":      {target, &ofReader, http.MethodGet, http.StatusForbidden},
		"UPDATE of the target only":     {target, &ofTargetOnly, http.MethodGet, http.StatusForbidden},
		"an unknown host":               {check("host", "z.web.example.com"), &ofMember, http.MethodGet, http.StatusForbidden},
		"another site":                  {check("host", "evil.example.org"), &ofMember, http.MethodGet, http.StatusForbidden},
		"a host of another domain":      {check("host", "a.web.example.com.evil.com"), &ofMember, http.MethodGet, http.StatusForbidden},
		"another port":                  {check("host", "a.web.example.com:8443"), &ofMember, http.MethodGet, http.StatusForbidden},
		"a public frontend":             {check("host", "c.open.example.com"), &ofMember, http.MethodGet, http.StatusForbidden},
		"a host with user info":         {check("host", "a.web.example.com@evil.example.org"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a host that is an address":     {check("host", "https://a.web.example.com"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a host with a path":            {check("host", "evil.example.org/a.web.example.com"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"two hosts":                     {check("host", "a.web.example.com", "evil.example.org"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"no host":                       {check("host"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a state that is no secret":     {check("state", "x"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"no state":                      {check("state"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a path of another host":        {check("path", "//evil.example.org"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a backslash path":              {check("path", `/\evil.example.org`), &ofMember, http.MethodGet, http.StatusBadRequest},
		"an address as the path":        {check("path", "https://evil.example.org"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a path with a line break":      {check("path", "/\r\nx"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"a path with a tab":             {check("path", "/\t/evil.example.org"), &ofMember, http.MethodGet, http.StatusBadRequest},
		"HEAD":                          {target, &ofMember, http.MethodHead, http.StatusBadRequest},
		"a bad host without a session":  {check("host", "a@evil"), nil, http.MethodGet, http.StatusBadRequest},
		"an unknown host of the reader": {check("host", "z.web.example.com"), &ofReader, http.MethodGet, http.StatusForbidden},
	} {
		got := open(tc.method, tc.query, tc.session)
		require.Equal(t, tc.status, got.status, "%s: %s", name, got.body)
		require.Empty(t, got.rawAddress, name)
		require.Equal(t, 1, logins(), name)
	}

	// Only a request that opens a page gets a code: another app of the site can send the Lax
	// cookie with an image or a fetch.
	for name, tc := range map[string]struct {
		session *session
		change  func(http.Header)
		status  int
	}{
		"an image of an app of the site": {&ofMember, func(h http.Header) { h.Set("Sec-Fetch-Mode", "no-cors"); h.Set("Sec-Fetch-Site", "same-site") }, http.StatusBadRequest},
		"no Sec-Fetch-Mode":              {&ofMember, func(h http.Header) { h.Del("Sec-Fetch-Mode") }, http.StatusBadRequest},
		"a fetch without a session":      {nil, func(h http.Header) { h.Set("Sec-Fetch-Mode", "cors") }, http.StatusBadRequest},
		"an Authorization with a cookie": {&ofMember, func(h http.Header) { h.Set("Authorization", "Bearer x") }, http.StatusBadRequest},
	} {
		got := open(http.MethodGet, target, tc.session, tc.change)
		require.Equal(t, tc.status, got.status, "%s: %s", name, got.body)
		require.Empty(t, got.rawAddress, name)
		require.Equal(t, 1, logins(), name)
	}
	// An inactive user is not logged in.
	exec(`UPDATE users SET is_active = false WHERE id = $1`, member.UUID())
	inactive := open(http.MethodGet, target, &ofMember)
	require.Equal(t, http.StatusFound, inactive.status, inactive.body)
	require.Equal(t, "webui.example.com", inactive.location.Host)
	require.Equal(t, 1, logins())
	exec(`UPDATE users SET is_active = true WHERE id = $1`, member.UUID())

	// The state of another ingress: the code is bound to the frontend of the host, and the callback
	// there takes it only with that state cookie.
	other := open(http.MethodGet, check("host", "p.web.example.com:8443"), &ofMember)
	require.Equal(t, http.StatusFound, other.status, other.body)
	require.Equal(t, "p.web.example.com:8443", other.location.Host)
	secrets = append(secrets, other.location.Query().Get("code"))
	var bound string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT ingress_frontend_id::text FROM ingress_access_logins WHERE ingress_frontend_id = $1`, b).Scan(&bound))
	require.Equal(t, 2, logins())

	// A failure of the database refuses the request and issues no code.
	exec(`ALTER TABLE ingress_access_logins RENAME TO ingress_access_logins_gone`)
	failed := open(http.MethodGet, target, &ofMember)
	require.Equal(t, http.StatusInternalServerError, failed.status)
	require.Empty(t, failed.rawAddress)

	var audit string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT string_agg(a::text, E'\n') FROM audit_logs a`).Scan(&audit))
	require.Contains(t, audit, "open_app")
	for _, value := range secrets {
		require.NotContains(t, logs.String(), value, "the log has a secret")
		require.NotContains(t, strings.Join(bodies, ""), value, "a response has a secret")
		require.NotContains(t, audit, value, "the audit has a secret")
	}
	require.NotContains(t, logs.String(), "lab/tree", "the log has a path of the app")
}
