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
	"github.com/jackc/pgx/v5/pgxpool"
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

const (
	appHost      = "a.web.example.com"
	otherAppHost = "p.web.example.com:8443"
	appComponent = "component-token-current"
)

// appLoginServer is a server with two apps of an authenticated group and a member who may open
// them. It keeps every secret it sees; no assertion prints one.
type appLoginServer struct {
	t       *testing.T
	pool    *pgxpool.Pool
	base    string
	member  entity.UserID
	logs    *logBuffer
	secrets []string
	bodies  strings.Builder
}

func newAppLoginServer(t *testing.T) *appLoginServer {
	t.Helper()
	s := &appLoginServer{t: t, logs: newLogBuffer()}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(s.logs, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	s.pool = migrationtest.New(t)
	domain := seed.NewDomain(t, s.pool, seed.Domain{})
	project := seed.NewProject(t, s.pool, seed.Project{Domain: domain})
	owner := seed.NewUser(t, s.pool, seed.User{Domain: domain})
	s.member = seed.NewUser(t, s.pool, seed.User{Domain: domain})
	seed.NewRole(t, s.pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{s.member}, Grants: []seed.Grant{{On: ingress.Kind{}.Type(), Perm: rbac.PermissionUpdate}}})
	s.exec(`UPDATE users SET is_active = true, state = 'ready', email_verified = true WHERE id = $1`, s.member.UUID())
	s.base = startedServerWith(t, s.pool, app.Options{PublicURL: "https://api.example.com"})

	rows := ingressFrontendRows{t: t, pool: s.pool}
	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	environment := rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: rows.scan(`INSERT INTO deployments
		(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		VALUES ('d', $1, $2, $3, $4, 'ready', 'ready', now(), 1, now()) RETURNING id`, domain.UUID(), project.UUID(), resourceGroup, owner.UUID())}
	rows.provision(deployment, project)
	group := rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain) VALUES ('web', 'authenticated', 'external', 'web.example.com') RETURNING id`)
	ingressGateway := rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'fake') RETURNING id`, group, environment)
	s.exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, sha256($2::bytea))`, ingressGateway, []byte(appComponent))
	first, second := 8000, 8001
	for _, frontend := range []ingressFrontendRow{
		{target: deployment, port: &first, group: group, subdomain: "a", listen: 443, state: "applied"},
		{target: deployment, port: &second, group: group, subdomain: "p", listen: 8443, state: "applied"},
	} {
		rows.provisionIngress(rows.add(frontend), project)
	}
	return s
}

func (s *appLoginServer) exec(sql string, args ...any) {
	s.t.Helper()
	_, err := s.pool.Exec(s.t.Context(), sql, args...)
	require.NoError(s.t, err, sql)
}

func (s *appLoginServer) secret() login.Secret {
	s.t.Helper()
	got, err := login.NewSecret(rand.Reader)
	require.NoError(s.t, err)
	s.secrets = append(s.secrets, got.Value)
	return got
}

// signIn returns a new login session of the member and its cookie value.
func (s *appLoginServer) signIn() (uuid.UUID, string) {
	s.t.Helper()
	got := s.secret()
	id := ingressFrontendRows{t: s.t, pool: s.pool}.scan(`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '30 days') RETURNING id`, s.member.UUID(), got.Hash)
	return id, got.Value
}

type callbackReply struct {
	status   int
	location string
	cookies  []*http.Cookie
	header   http.Header
	body     string
}

func (s *appLoginServer) send(req *http.Request) (callbackReply, error) {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return callbackReply{}, err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return callbackReply{}, err
	}
	return callbackReply{status: res.StatusCode, location: res.Header.Get("Location"), cookies: res.Cookies(), header: res.Header, body: string(body)}, nil
}

// request is the ext_authz request of an app request with the Cookie header.
func (s *appLoginServer) request(in appRequest) *http.Request {
	s.t.Helper()
	if in.method == "" {
		in.method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(s.t.Context(), in.method, s.base, nil)
	require.NoError(s.t, err)
	req.URL.Opaque = "/ext-authz" + in.path
	req.Host = in.host
	req.Header.Set("X-Backendai-Component-Token", appComponent)
	for k, v := range in.headers {
		req.Header.Set(k, v)
	}
	return req
}

func (s *appLoginServer) app(in appRequest) callbackReply {
	s.t.Helper()
	got, err := s.send(s.request(in))
	require.NoError(s.t, err)
	s.bodies.WriteString(got.body)
	return got
}

// appCallback is what the login check of one page GET gave the browser.
type appCallback struct {
	code, state string
	session     uuid.UUID
}

func (c appCallback) request(host string) appRequest {
	return appRequest{
		host: host, path: "/.backendai/callback?" + url.Values{"code": {c.code}, "state": {c.state}}.Encode(),
		headers: map[string]string{"Cookie": ingressfrontend.StateCookieName + "=" + c.state, "Sec-Fetch-Mode": "navigate"},
	}
}

// check signs the member in and passes the login check of the host with the return path.
func (s *appLoginServer) check(host, returnPath string) appCallback {
	s.t.Helper()
	id, session := s.signIn()
	out := appCallback{state: s.secret().Value, session: id}
	query := url.Values{"host": {host}, "state": {out.state}, "path": {returnPath}}.Encode()
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, s.base+"/api/v2/auth/app-login?"+query, nil)
	require.NoError(s.t, err)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.AddCookie(&http.Cookie{Name: "bai_session", Value: session})
	got, err := s.send(req)
	require.NoError(s.t, err)
	require.Equal(s.t, http.StatusFound, got.status, got.body)
	location, err := url.Parse(got.location)
	require.NoError(s.t, err)
	out.code = location.Query().Get("code")
	s.secrets = append(s.secrets, out.code)
	return out
}

func (s *appLoginServer) refused(name string, in appRequest) string {
	s.t.Helper()
	got := s.app(in)
	require.Equal(s.t, http.StatusUnauthorized, got.status, name)
	require.Empty(s.t, got.location, name)
	require.Empty(s.t, got.cookies, name)
	require.Equal(s.t, "no-store", got.header.Get("Cache-Control"), name)
	require.Equal(s.t, "no-referrer", got.header.Get("Referrer-Policy"), name)
	require.Contains(s.t, got.body, "open the address of the app again", name)
	return got.body
}

// appLogin is a callback that was taken, its answer and the app cookie it set.
type appLogin struct {
	callback appCallback
	reply    callbackReply
	cookie   string
}

// login passes the login check and takes the callback.
func (s *appLoginServer) login(host, returnPath string) appLogin {
	s.t.Helper()
	callback := s.check(host, returnPath)
	got := s.app(callback.request(host))
	require.Equal(s.t, http.StatusFound, got.status, got.body)
	require.Len(s.t, got.cookies, 2)
	s.secrets = append(s.secrets, got.cookies[0].Value)
	return appLogin{callback: callback, reply: got, cookie: got.cookies[0].Value}
}

// use is a request of the app with the app cookie.
func (s *appLoginServer) use(host, cookie string) callbackReply {
	s.t.Helper()
	return s.app(appRequest{host: host, path: "/lab", headers: map[string]string{
		"Cookie": ingressfrontend.AppCookieName + "=" + cookie, "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none",
	}})
}

func (s *appLoginServer) requireNoSecretKept() {
	s.t.Helper()
	var audit string
	require.NoError(s.t, s.pool.QueryRow(s.t.Context(), `SELECT string_agg(a::text, E'\n') FROM audit_logs a`).Scan(&audit))
	for i, value := range s.secrets {
		require.NotEmpty(s.t, value, "secret %d", i)
		require.False(s.t, strings.Contains(s.logs.String(), value), "the log has secret %d", i)
		require.False(s.t, strings.Contains(s.bodies.String(), value), "a response has secret %d", i)
		require.False(s.t, strings.Contains(audit, value), "the audit has secret %d", i)
	}
}

//nolint:paralleltest // newAppLoginServer replaces the default logger
func TestServerGivesTheAppCookieAtTheCallback(t *testing.T) {
	s := newAppLoginServer(t)
	first := s.login(appHost, "/lab/tree?x=1&y=%2F")
	callback, got, cookie := first.callback, first.reply, first.cookie
	require.Equal(t, "https://a.web.example.com/lab/tree?x=1&y=%2F", got.location)
	require.Equal(t, "no-store", got.header.Get("Cache-Control"))
	require.Equal(t, "no-referrer", got.header.Get("Referrer-Policy"))
	require.Empty(t, got.body)
	set, cleared := got.cookies[0], got.cookies[1]
	require.Equal(t, ingressfrontend.AppCookieName, set.Name)
	require.Equal(t, ingressfrontend.StateCookieName, cleared.Name)
	require.Empty(t, cleared.Value)
	require.Negative(t, cleared.MaxAge)
	for _, c := range got.cookies {
		require.Equal(t, "/", c.Path, c.Name)
		require.Empty(t, c.Domain, c.Name)
		require.True(t, c.Secure && c.HttpOnly, c.Name)
		require.Equal(t, http.SameSiteLaxMode, c.SameSite, c.Name)
	}
	require.Zero(t, set.MaxAge)
	require.False(t, cookie == callback.code || cookie == callback.state, "the cookie is a new secret")
	_, isSecret := login.HashSecret(cookie)
	require.True(t, isSecret)

	require.Equal(t, http.StatusOK, s.use(appHost, cookie).status)
	// An encoded form of the callback path is the callback too: the request does not reach the app
	// with the cookie that allows its other requests.
	for _, path := range []string{"/%2ebackendai/callback", "/.backendai%2Fcallback", "/%2Ebackendai%2fcallback"} {
		s.refused(path, appRequest{host: appHost, path: path, headers: map[string]string{
			"Cookie": ingressfrontend.AppCookieName + "=" + cookie, "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none",
		}})
	}
	require.Equal(t, http.StatusUnauthorized, s.app(appRequest{host: otherAppHost, path: "/", headers: map[string]string{
		"Cookie": ingressfrontend.AppCookieName + "=" + cookie, "Sec-Fetch-Site": "same-origin",
	}}).status, "the cookie at another app")

	// A logout applies to the next request: a page goes to the login check.
	s.exec(`UPDATE login_sessions SET status = 'revoked', invalidated_at = now() WHERE id = $1`, callback.session)
	after := s.use(appHost, cookie)
	require.Equal(t, http.StatusFound, after.status)
	require.True(t, strings.HasPrefix(after.location, "https://api.example.com/api/v2/auth/app-login?"))
	s.secrets = append(s.secrets, after.cookies[0].Value)

	second := s.login(appHost, "/").cookie
	s.exec(`UPDATE users SET is_active = false WHERE id = $1`, s.member.UUID())
	require.NotEqual(t, http.StatusOK, s.use(appHost, second).status, "an inactive user")
	s.exec(`UPDATE users SET is_active = true WHERE id = $1`, s.member.UUID())
	require.Equal(t, http.StatusOK, s.use(appHost, second).status)
	s.exec(`DELETE FROM role_user_relations WHERE user_id = $1`, s.member.UUID())
	require.NotEqual(t, http.StatusOK, s.use(appHost, second).status, "a revoked UPDATE")
	s.requireNoSecretKept()
}

//nolint:paralleltest // newAppLoginServer replaces the default logger
func TestServerRefusesACallbackItMayNotTake(t *testing.T) {
	s := newAppLoginServer(t)
	valid := s.check(appHost, "/")
	// with is the callback with other headers or another path.
	with := func(change func(*appRequest)) appRequest {
		in := valid.request(appHost)
		change(&in)
		return in
	}
	cookie := func(value string) appRequest {
		return with(func(in *appRequest) { in.headers = map[string]string{"Cookie": value} })
	}
	const state = ingressfrontend.StateCookieName
	other := s.secret().Value
	query := func(q url.Values) appRequest {
		return with(func(in *appRequest) { in.path = "/.backendai/callback?" + q.Encode() })
	}
	var answers []string
	for name, in := range map[string]appRequest{
		"no state cookie":               cookie("a=1"),
		"another state cookie":          cookie(state + "=" + other),
		"two state cookies":             cookie(state + "=" + valid.state + "; " + state + "=" + valid.state),
		"the state after a comma":       cookie("a=1," + state + "=" + valid.state),
		"a longer cookie name":          cookie(state + "x=" + valid.state),
		"the name in another case":      cookie(strings.ToUpper(state) + "=" + valid.state),
		"another state with its cookie": with(func(in *appRequest) { *in = appCallback{code: valid.code, state: other}.request(appHost) }),
		"another app address":           valid.request(otherAppHost),
		"no code":                       query(url.Values{"state": {valid.state}}),
		"two codes":                     query(url.Values{"state": {valid.state}, "code": {valid.code, valid.code}}),
		"two states":                    query(url.Values{"state": {valid.state, valid.state}, "code": {valid.code}}),
		"a code that is no secret":      query(url.Values{"state": {valid.state}, "code": {"x"}}),
		"an unknown code":               query(url.Values{"state": {valid.state}, "code": {other}}),
		"a POST":                        with(func(in *appRequest) { in.method = http.MethodPost }),
		"a HEAD":                        with(func(in *appRequest) { in.method = http.MethodHead }),
		"a preflight": with(func(in *appRequest) {
			in.method = http.MethodOptions
			in.headers = map[string]string{"Origin": "https://evil.example.org", "Access-Control-Request-Method": "GET"}
		}),
	} {
		if in.method == http.MethodHead {
			require.Equal(t, http.StatusUnauthorized, s.app(in).status, name)
			continue
		}
		answers = append(answers, s.refused(name, in))
	}
	// refusedCheck is a callback of a fresh login check after the change.
	refusedCheck := func(name string, change func(appCallback), restore func()) {
		t.Helper()
		callback := s.check(appHost, "/")
		change(callback)
		answers = append(answers, s.refused(name, callback.request(appHost)))
		restore()
	}
	refusedCheck("an expired code", func(c appCallback) {
		s.exec(`UPDATE ingress_access_logins SET code_expires_at = $2 WHERE login_session_id = $1`, c.session, time.Now().Add(-time.Second))
	}, func() {})
	refusedCheck("a logged out session", func(c appCallback) {
		s.exec(`UPDATE login_sessions SET status = 'revoked', invalidated_at = now() WHERE id = $1`, c.session)
	}, func() {})
	refusedCheck("an inactive user", func(appCallback) {
		s.exec(`UPDATE users SET is_active = false WHERE id = $1`, s.member.UUID())
	}, func() { s.exec(`UPDATE users SET is_active = true WHERE id = $1`, s.member.UUID()) })
	roles := s.check(appHost, "/")
	s.exec(`CREATE TABLE kept_roles AS SELECT * FROM role_user_relations`)
	s.exec(`DELETE FROM role_user_relations WHERE user_id = $1`, s.member.UUID())
	answers = append(answers, s.refused("a revoked UPDATE", roles.request(appHost)))
	s.exec(`INSERT INTO role_user_relations SELECT * FROM kept_roles`)

	// Every refusal before took nothing: the code still works, once.
	got := s.app(valid.request(appHost))
	require.Equal(t, http.StatusFound, got.status, got.body)
	s.secrets = append(s.secrets, got.cookies[0].Value)
	answers = append(answers, s.refused("a used code", valid.request(appHost)))

	// No answer tells which check failed; the request id aside, they are one.
	distinct := map[string]bool{}
	for _, body := range answers {
		distinct[body] = true
	}
	require.Len(t, distinct, 1)

	// A failure of the database refuses the request and sets no cookie.
	failing := s.check(appHost, "/")
	s.exec(`ALTER TABLE ingress_access_logins RENAME TO ingress_access_logins_gone`)
	failed := s.app(failing.request(appHost))
	require.Equal(t, http.StatusInternalServerError, failed.status)
	require.Empty(t, failed.cookies)
	require.Empty(t, failed.location)
	require.Equal(t, "no-store", failed.header.Get("Cache-Control"))
	require.Equal(t, "no-referrer", failed.header.Get("Referrer-Policy"))
	s.requireNoSecretKept()
}

//nolint:paralleltest // newAppLoginServer replaces the default logger
func TestServerReturnsFromTheCallbackInsideTheApp(t *testing.T) {
	s := newAppLoginServer(t)
	for path, want := range map[string]string{
		"/.//evil.example":            "/.//evil.example",
		"/%2F%2Fevil.example":         "/%2F%2Fevil.example",
		"/.backendai/callback":        "/",
		"/.backendai/callback?code=a": "/",
		"/x/../.backendai/callback":   "/",
	} {
		got := s.login(appHost, path).reply
		require.Equal(t, "https://a.web.example.com"+want, got.location, path)
	}
	got := s.login(otherAppHost, "/").reply
	require.Equal(t, "https://p.web.example.com:8443/", got.location)
}

//nolint:paralleltest // newAppLoginServer replaces the default logger
func TestServerTakesACodeOnce(t *testing.T) {
	s := newAppLoginServer(t)
	callback := s.check(appHost, "/")
	// The row is held until both requests wait to take it, so both have read it.
	tx, err := s.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(t.Context()) }()
	_, err = tx.Exec(t.Context(), `SELECT 1 FROM ingress_access_logins WHERE login_session_id = $1 FOR UPDATE`, callback.session)
	require.NoError(t, err)

	type answer struct {
		reply callbackReply
		err   error
	}
	answers := make(chan answer, 2)
	for range 2 {
		req := s.request(callback.request(appHost))
		go func() {
			got, err := s.send(req)
			answers <- answer{reply: got, err: err}
		}()
	}
	require.Eventually(t, func() bool {
		var waiting int
		err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting == 2
	}, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(t.Context()))

	var statuses []int
	for range 2 {
		got := <-answers
		require.NoError(t, got.err)
		statuses = append(statuses, got.reply.status)
	}
	require.ElementsMatch(t, []int{http.StatusFound, http.StatusUnauthorized}, statuses)
}
