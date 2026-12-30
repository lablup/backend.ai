package app_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// namedAuth authenticates the bearer token of a user by its name.
type namedAuth map[string]requestctx.ActorUser

func (a namedAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if actor, ok := a[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]; ok {
		return actor, nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

const accessTokenFields = `fieldId ingressFrontendId userId expiresAt createdAt`

// accessTokenFixture holds a frontend of a deployment and one of a session in a project, and
// one of a deployment in another project.
type accessTokenFixture struct {
	t    *testing.T
	rows ingressFrontendRows
	base string
	logs *logBuffer
	// deployment, session, hidden and releasing are frontend ids.
	deployment, session, hidden, releasing string
	project                                entity.ProjectID
	admin                                  entity.UserID
	// secrets are the secret parts of the issued tokens and answers the bodies of every
	// answer that is not an issue.
	secrets []string
	answers []string
}

// answer is the status, the error code and the data of one request of either API.
type answer struct {
	status int
	code   string
	data   map[string]any
}

func (f *accessTokenFixture) rest(user, method, path, body string) answer {
	f.t.Helper()
	r := as(f.t, user).do(method, f.base+"/v2/"+path, body)
	out := answer{status: r.status, data: r.body}
	out.code, _ = r.body["error_code"].(string)
	f.note(out, r.body)
	return out
}

// gql runs one operation and returns the value of its root field.
func (f *accessTokenFixture) gql(user, query string, variables map[string]any) answer {
	f.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	require.NoError(f.t, err)
	r := as(f.t, user).do(http.MethodPost, f.base+"/admin/gql", string(body))
	out := answer{status: r.status}
	if errs, ok := r.body["errors"].([]any); ok {
		ext, _ := errs[0].(map[string]any)["extensions"].(map[string]any)
		out.code, _ = ext["code"].(string)
	} else {
		for _, v := range r.body["data"].(map[string]any) {
			out.data, _ = v.(map[string]any)
		}
	}
	f.note(out, r.body)
	return out
}

// note keeps the body of an answer, unless it is the answer of an issue, whose secret it keeps.
func (f *accessTokenFixture) note(a answer, body map[string]any) {
	f.t.Helper()
	if token, ok := a.data["token"].(string); ok && a.code == "" {
		id, secret, found := strings.Cut(token, ".")
		require.True(f.t, found, "the token is not <row id>.<secret>")
		issued, _ := a.data["access_token"].(map[string]any)
		if issued == nil {
			issued, _ = a.data["accessToken"].(map[string]any)
		}
		require.True(f.t, issued["id"] == id || issued["fieldId"] == id, "the token does not start with its row id")
		f.secrets = append(f.secrets, secret)
		return
	}
	raw, err := json.Marshal(body)
	require.NoError(f.t, err)
	f.answers = append(f.answers, string(raw))
}

const createTokenMutation = `mutation($id: UUID!, $input: CreateIngressAccessTokenInput!) { createIngressAccessToken(ingressFrontendId: $id, input: $input) { token accessToken { ` + accessTokenFields + ` } } }`

// issue creates a token over both APIs. An empty expiry leaves it out.
func (f *accessTokenFixture) issue(user, frontend, expires string) (answer, answer) {
	f.t.Helper()
	body, input := `{}`, map[string]any{}
	if expires != "" {
		body, input = `{"expires_at":"`+expires+`"}`, map[string]any{"expiresAt": expires}
	}
	return f.rest(user, http.MethodPost, "ingress-frontends/"+frontend+"/access-tokens", body),
		f.gql(user, createTokenMutation, map[string]any{"id": frontend, "input": input})
}

// refusal is the status of REST and the error code of both APIs.
type refusal struct {
	status int
	code   string
}

// refused checks the status and the error code of the REST answer and the same error code of
// the GraphQL answer. The answers are not printed: a wrong one could hold a token.
func (f *accessTokenFixture) refused(step string, want refusal, rest, gql answer) {
	f.t.Helper()
	require.Equal(f.t, want.status, rest.status, "%s: REST status, code %q", step, rest.code)
	require.Equal(f.t, want.code, rest.code, "%s: REST code", step)
	require.Equal(f.t, want.code, gql.code, "%s: GraphQL code", step)
}

func (f *accessTokenFixture) get(user, id string) (answer, answer) {
	f.t.Helper()
	return f.rest(user, http.MethodGet, "ingress-access-tokens/"+id, ""),
		f.gql(user, `query($id: UUID!) { ingressAccessToken(id: $id) { `+accessTokenFields+` } }`, map[string]any{"id": id})
}

func (f *accessTokenFixture) purge(user, id string) (answer, answer) {
	f.t.Helper()
	// A purge that succeeds over REST leaves GraphQL none: use it for refusals.
	return f.rest(user, http.MethodPost, "ingress-access-tokens/"+id+"/purge", ""),
		f.gql(user, `mutation($id: UUID!) { purgeIngressAccessToken(id: $id) { `+accessTokenFields+` } }`, map[string]any{"id": id})
}

// search lists the tokens of a frontend over both APIs. filter and orderBy are GraphQL
// values; the REST body has the same values with the REST names.
func (f *accessTokenFixture) search(user, frontend string, filter, orderBy any) (answer, answer) {
	f.t.Helper()
	body := map[string]any{}
	if filter != nil {
		body["filter"] = filter
	}
	if orderBy != nil {
		body["order_by"] = orderBy
	}
	raw, err := json.Marshal(body)
	require.NoError(f.t, err)
	snake := strings.NewReplacer("expiresAt", "expires_at", "createdAt", "created_at", "notEquals", "not_equals", "fieldId", "id", `"ASC"`, `"asc"`, `"DESC"`, `"desc"`)
	rest := f.rest(user, http.MethodPost, "ingress-frontends/"+frontend+"/access-tokens/search", snake.Replace(string(raw)))
	const query = `query($id: UUID!, $filter: IngressAccessTokenFilter, $orderBy: [IngressAccessTokenOrderBy!]) { ingressFrontend(id: $id) { accessTokens(filter: $filter, orderBy: $orderBy) { totalCount items { ` + accessTokenFields + ` } } } }`
	gql := f.gql(user, query, map[string]any{"id": frontend, "filter": filter, "orderBy": orderBy})
	if gql.data != nil {
		gql.data, _ = gql.data["accessTokens"].(map[string]any)
	}
	return rest, gql
}

// ids are the token ids of a page of either API.
func ids(t *testing.T, a answer) []string {
	t.Helper()
	require.Empty(t, a.code)
	out := []string{}
	for _, item := range a.data["items"].([]any) {
		m := item.(map[string]any)
		id, ok := m["id"].(string)
		if !ok {
			id = m["fieldId"].(string)
		}
		out = append(out, id)
	}
	return out
}

// restToken is a GraphQL token in the names of REST.
func restToken(m map[string]any) map[string]any {
	return map[string]any{"id": m["fieldId"], "ingress_frontend_id": m["ingressFrontendId"], "user_id": m["userId"], "expires_at": m["expiresAt"], "created_at": m["createdAt"]}
}

func newAccessTokenFixture(t *testing.T) *accessTokenFixture {
	t.Helper()
	logs, _ := captureLogs(t)
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	other := seed.NewProject(t, pool, seed.Project{Domain: domain})
	users := map[string]entity.UserID{}
	auth := namedAuth{}
	for name, role := range map[string]rbac.SystemRole{"admin": rbac.Superadmin, "monitor": rbac.Monitor, "editor": rbac.User, "reader": rbac.User, "outsider": rbac.User, "app": rbac.User, "peer": rbac.User} {
		users[name] = seed.NewUser(t, pool, seed.User{Domain: domain})
		auth[name] = requestctx.ActorUser{ID: users[name], Role: role}
	}
	grants := func(user string, perms []rbac.Permission) {
		g := []seed.Grant{{On: ingressgroup.Type(), Perm: rbac.PermissionRead}}
		for _, perm := range perms {
			g = append(g, seed.Grant{On: entity.DeploymentKind{}.Type(), Perm: perm}, seed.Grant{On: entity.SessionKind{}.Type(), Perm: perm})
		}
		seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{users[user]}, Grants: g})
	}
	grants("editor", []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionHardDelete})
	grants("reader", []rbac.Permission{rbac.PermissionRead})
	// app and peer have the USE only, and the bits a user has on itself.
	for _, name := range []string{"app", "peer"} {
		seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{users[name]}, Grants: []seed.Grant{
			{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUse}, {On: entity.SessionKind{}.Type(), Perm: rbac.PermissionUse},
		}})
		seed.NewRole(t, pool, seed.Role{Scope: users[name].Runtime(), Users: []entity.UserID{users[name]}, Grants: []seed.Grant{
			{On: entity.UserKind{}.Type(), Perm: rbac.PermissionRead}, {On: entity.UserKind{}.Type(), Perm: rbac.PermissionUpdate},
		}})
	}
	f := &accessTokenFixture{t: t, logs: logs, project: project, admin: users["admin"], rows: ingressFrontendRows{t: t, pool: pool}}
	f.base = startedServerAs(t, pool, auth) + app.APIPrefix

	profile := f.rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := f.rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	deployment := func(name string, in entity.ProjectID) entity.RuntimeID {
		id := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: f.rows.scan(`INSERT INTO deployments
			(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, open_to_public, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, false, now()) RETURNING id`,
			name, domain.UUID(), in.UUID(), resourceGroup, users["admin"].UUID())}
		f.rows.provision(id, in)
		return id
	}
	mine, theirs := deployment("mine", project), deployment("theirs", other)
	session := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	f.rows.provision(session, project)

	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-groups", `{"name":"web","purpose":"public","network":"external","wildcard_domain":"web.example.com"}`)
	wantStatus(t, "group", r, http.StatusCreated)
	group := uuid.MustParse(r.body["id"].(string))
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGroupUse{group: group, project: project})
		return err
	}))
	port, appName := 8000, "jupyter"
	f.deployment = f.rows.add(ingressFrontendRow{target: mine, port: &port, group: group, subdomain: "a", listen: 443, state: "pending"})
	f.session = f.rows.add(ingressFrontendRow{target: session, app: &appName, group: group, subdomain: "b", listen: 443, state: "applied"})
	f.hidden = f.rows.add(ingressFrontendRow{target: theirs, port: &port, group: group, subdomain: "c", listen: 443, state: "pending"})
	other8001 := 8001
	f.releasing = f.rows.add(ingressFrontendRow{target: mine, port: &other8001, group: group, subdomain: "d", listen: 443, state: "releasing"})
	return f
}

// insert writes a token the API cannot make: an expired one, or one without an expiry, which
// only a deployment group issues.
func (f *accessTokenFixture) insert(frontend string, expires *time.Time, deploymentGroup bool) string {
	f.t.Helper()
	var group *uuid.UUID
	if deploymentGroup {
		id := f.rows.scan(`INSERT INTO deployment_groups (project_id, owner_id, name, state) VALUES ($1, $2, 'g', 'ready') RETURNING id`,
			f.project.UUID(), f.admin.UUID())
		group = &id
	}
	sum := sha256.Sum256([]byte(uuid.Must(uuid.NewV7()).String()))
	return f.rows.scan(`INSERT INTO ingress_access_tokens (ingress_frontend_id, token_hash, expires_at, deployment_group_id)
		VALUES ($1, $2, $3, $4) RETURNING id`, frontend, sum[:], expires, group).String()
}

// dump is the text of every row of a table.
func (f *accessTokenFixture) dump(table string) string {
	f.t.Helper()
	var text string
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT COALESCE(string_agg(t::text, E'\n'), '') FROM `+table+` t`).Scan(&text))
	return text
}

// noSecrets checks that no secret or hash of an issued token is in the logs, the audit
// records or an answer other than its issue, and that no secret is in the token rows.
func (f *accessTokenFixture) noSecrets() {
	f.t.Helper()
	require.NotEmpty(f.t, f.secrets)
	audit := f.dump("audit_logs") + f.dump("audit_log_scopes")
	require.Contains(f.t, audit, "create_ingress_access_token")
	require.Contains(f.t, f.logs.String(), "/access-tokens")
	places := map[string]string{"logs": f.logs.String(), "audit": audit, "answers": strings.Join(f.answers, "\n")}
	rows := f.dump("ingress_access_tokens")
	for i, secret := range f.secrets {
		require.False(f.t, strings.Contains(rows, secret), "the token rows hold the secret %d", i)
		sum := sha256.Sum256([]byte(secret))
		forms := []string{
			secret, hex.EncodeToString(sum[:]), base64.StdEncoding.EncodeToString(sum[:]),
			base64.RawURLEncoding.EncodeToString(sum[:]), strings.Trim(fmt.Sprintf("%v", sum[:]), "[]"),
		}
		for name, text := range places {
			for form, value := range forms {
				require.False(f.t, strings.Contains(text, value), "the %s hold form %d of the token %d", name, form, i)
			}
		}
	}
}

func TestServerServesIngressAccessTokens(t *testing.T) {
	f := newAccessTokenFixture(t)
	day := 24 * time.Hour
	at := func(d time.Duration) string {
		return time.Now().Add(d).UTC().Truncate(time.Second).Format(time.RFC3339)
	}

	for _, frontend := range []string{f.deployment, f.session} {
		// An issue without an expiry gives 90 days, and a get has neither the text nor the hash.
		restIssued, gqlIssued := f.issue("editor", frontend, "")
		require.Equal(t, http.StatusCreated, restIssued.status, "code %q", restIssued.code)
		require.Empty(t, gqlIssued.code)
		restMade, gqlMade := restIssued.data["access_token"].(map[string]any), gqlIssued.data["accessToken"].(map[string]any)
		for _, made := range []map[string]any{restMade, restToken(gqlMade)} {
			expires, err := time.Parse(time.RFC3339, made["expires_at"].(string))
			require.NoError(t, err)
			require.WithinDuration(t, time.Now().Add(90*day), expires, time.Hour)
			require.Equal(t, frontend, made["ingress_frontend_id"])
		}
		for _, user := range []string{"editor", "reader", "monitor"} {
			rest, gql := f.get(user, restMade["id"].(string))
			require.Equal(t, restMade, rest.data, user)
			require.Equal(t, restMade, restToken(gql.data), user)
		}
		rest, gql := f.search("reader", frontend, nil, nil)
		require.Equal(t, []string{gqlMade["fieldId"].(string), restMade["id"].(string)}, ids(t, rest))
		require.Equal(t, ids(t, rest), ids(t, gql))
		require.Equal(t, restMade, rest.data["items"].([]any)[1])
		require.EqualValues(t, 2, rest.data["total_count"])
		require.EqualValues(t, 2, gql.data["totalCount"])

		// An expiry that is named is kept.
		named := at(10 * day)
		restIssued, gqlIssued = f.issue("admin", frontend, named)
		require.Equal(t, http.StatusCreated, restIssued.status, "code %q", restIssued.code)
		require.Empty(t, gqlIssued.code)
		require.Equal(t, restIssued.data["access_token"].(map[string]any)["expires_at"], gqlIssued.data["accessToken"].(map[string]any)["expiresAt"])
	}
	for _, field := range []string{"token", "tokenHash"} {
		a := f.gql("admin", `{ ingressAccessToken(id: "`+uuid.Must(uuid.NewV7()).String()+`") { `+field+` } }`, nil)
		require.Equal(t, http.StatusUnprocessableEntity, a.status, field)
	}

	// An expiry that is past or more than 365 days away is refused.
	for _, expires := range []string{at(-time.Hour), at(366 * day)} {
		rest, gql := f.issue("editor", f.deployment, expires)
		f.refused(expires, refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, rest, gql)
	}

	// With the READ only the issue and the purge are forbidden. Without it a frontend answers
	// as one that does not exist, and so does a token.
	missing := uuid.Must(uuid.NewV7()).String()
	for _, user := range []string{"reader", "monitor"} {
		rest, gql := f.issue(user, f.deployment, "")
		f.refused(user+" issue", refusal{http.StatusForbidden, "ingress-access-token_create_forbidden"}, rest, gql)
	}
	restIssued, gqlIssued := f.issue("admin", f.hidden, "")
	require.Empty(t, gqlIssued.code)
	hidden := restIssued.data["access_token"].(map[string]any)["id"].(string)
	same := func(step, code string, do func(id string) (answer, answer), id string) {
		rest, gql := do(id)
		f.refused(step, refusal{http.StatusBadRequest, code}, rest, gql)
		noRest, noGQL := do(missing)
		f.refused(step+" missing", refusal{http.StatusBadRequest, code}, noRest, noGQL)
		require.Equal(t, rest.data["msg"], noRest.data["msg"], step)
	}
	same("issue", "ingress-access-token_create_bad-request", func(id string) (answer, answer) { return f.issue("editor", id, "") }, f.hidden)
	// The search of GraphQL is under the get of the frontend, which refuses first.
	for _, id := range []string{f.hidden, missing} {
		rest, gql := f.search("editor", id, nil, nil)
		require.Equal(t, http.StatusBadRequest, rest.status)
		require.Equal(t, "ingress-access-token_search_bad-request", rest.code)
		require.Equal(t, "ingress-frontend_read_bad-request", gql.code)
	}
	for _, user := range []string{"editor", "outsider"} {
		same(user+" get", "ingress-access-token_read_bad-request", func(id string) (answer, answer) { return f.get(user, id) }, hidden)
		same(user+" purge", "ingress-access-token_purge_bad-request", func(id string) (answer, answer) { return f.purge(user, id) }, hidden)
	}

	// A releasing frontend takes no token.
	rest, gql := f.issue("editor", f.releasing, "")
	f.refused("releasing", refusal{http.StatusConflict, "ingress-access-token_create_conflict"}, rest, gql)

	// A token of a deployment group is read and not purged.
	groupToken := f.insert(f.deployment, nil, true)
	rest, gql = f.get("reader", groupToken)
	require.Nil(t, rest.data["expires_at"])
	require.Equal(t, rest.data, restToken(gql.data))
	rest, gql = f.purge("editor", groupToken)
	f.refused("group purge", refusal{http.StatusConflict, "ingress-access-token_purge_conflict"}, rest, gql)

	// The reader may not purge; the editor purges once, and then the token is gone.
	first, second := f.insert(f.session, new(time.Now().Add(day)), false), f.insert(f.session, new(time.Now().Add(day)), false)
	for _, user := range []string{"reader", "monitor"} {
		rest, gql = f.purge(user, first)
		f.refused(user+" purge", refusal{http.StatusForbidden, "ingress-access-token_purge_forbidden"}, rest, gql)
	}
	purged := f.rest("editor", http.MethodPost, "ingress-access-tokens/"+first+"/purge", "")
	require.Equal(t, http.StatusOK, purged.status)
	require.Equal(t, first, purged.data["id"])
	purged = f.gql("editor", `mutation($id: UUID!) { purgeIngressAccessToken(id: $id) { fieldId } }`, map[string]any{"id": second})
	require.Equal(t, second, purged.data["fieldId"])
	for _, id := range []string{first, second} {
		rest, gql = f.get("editor", id)
		f.refused("get purged", refusal{http.StatusBadRequest, "ingress-access-token_read_bad-request"}, rest, gql)
		rest, gql = f.purge("editor", id)
		f.refused("purge twice", refusal{http.StatusBadRequest, "ingress-access-token_purge_bad-request"}, rest, gql)
		rest, gql = f.purge("admin", id)
		f.refused("purge twice as superadmin", refusal{http.StatusNotFound, "ingress-access-token_purge_not-found"}, rest, gql)
	}

	f.noSecrets()
}

func TestServerSearchesIngressAccessTokens(t *testing.T) {
	f := newAccessTokenFixture(t)
	day := 24 * time.Hour
	now := time.Now().UTC().Truncate(time.Second)
	expired := f.insert(f.deployment, new(now.Add(-day)), false)
	later := f.insert(f.deployment, new(now.Add(2*day)), false)
	sooner := f.insert(f.deployment, new(now.Add(day)), false)
	forever := f.insert(f.deployment, nil, true)
	when := now.Format(time.RFC3339)

	both := func(filter, orderBy any) []string {
		rest, gql := f.search("reader", f.deployment, filter, orderBy)
		require.Equal(t, ids(t, rest), ids(t, gql), "%v %v", filter, orderBy)
		require.EqualValues(t, len(ids(t, rest)), rest.data["total_count"])
		require.EqualValues(t, len(ids(t, gql)), gql.data["totalCount"])
		return ids(t, rest)
	}
	require.Equal(t, []string{forever, sooner, later, expired}, both(nil, nil))
	require.Equal(t, []string{expired}, both(map[string]any{"expiresAt": map[string]any{"before": when}}, nil))
	require.Equal(t, []string{sooner, later}, both(map[string]any{"expiresAt": map[string]any{"after": when}}, nil))
	require.Equal(t, []string{forever, later, expired},
		both(map[string]any{"expiresAt": map[string]any{"notEquals": now.Add(day).Format(time.RFC3339)}}, nil))
	require.Equal(t, []string{sooner}, both(map[string]any{"fieldId": map[string]any{"equals": sooner}}, nil))
	ascending := both(nil, []any{map[string]any{"expiresAt": "ASC"}})
	require.Equal(t, []string{expired, sooner, later, forever}, ascending)
	require.Equal(t, []string{expired, later, sooner, forever}, both(nil, []any{map[string]any{"createdAt": "ASC"}}))

	require.Empty(t, both(map[string]any{"createdAt": map[string]any{"before": "2000-01-01T00:00:00Z"}}, nil))

	// The second of the four tokens: the limit and the offset are both applied.
	page := f.rest("reader", http.MethodPost, "ingress-frontends/"+f.deployment+"/access-tokens/search", `{"limit":1,"offset":1}`)
	require.Equal(t, []string{sooner}, ids(t, page))
	require.EqualValues(t, 4, page.data["total_count"])
	page = f.gql("reader", `query($id: UUID!) { ingressFrontend(id: $id) { accessTokens(limit: 1, offset: 1) { totalCount items { fieldId } } } }`, map[string]any{"id": f.deployment})
	page.data, _ = page.data["accessTokens"].(map[string]any)
	require.Equal(t, []string{sooner}, ids(t, page))
	require.EqualValues(t, 4, page.data["totalCount"])

	for name, orderBy := range map[string]any{
		"empty":    []any{},
		"two keys": []any{map[string]any{"createdAt": "ASC", "expiresAt": "ASC"}},
		"no key":   []any{map[string]any{}},
	} {
		rest, gql := f.search("reader", f.deployment, nil, orderBy)
		require.Equal(t, http.StatusBadRequest, rest.status, name)
		require.NotEmpty(t, gql.code, name)
		require.Nil(t, gql.data, name)
	}
	for _, body := range []string{
		`{"order_by":[{"expires_at":"up"}]}`, `{"filter":{"expires_at":{"before":"soon"}}}`,
		`{"filter":{"id":{"equals":"x"}}}`, `{"limit":-1}`,
	} {
		a := f.rest("reader", http.MethodPost, "ingress-frontends/"+f.deployment+"/access-tokens/search", body)
		require.Equal(t, http.StatusBadRequest, a.status, body)
	}
	const query = `query($id: UUID!, $filter: IngressAccessTokenFilter, $orderBy: [IngressAccessTokenOrderBy!]) { ingressFrontend(id: $id) { accessTokens(filter: $filter, orderBy: $orderBy) { totalCount } } }`
	for _, variables := range []map[string]any{
		{"orderBy": []any{map[string]any{"expiresAt": "up"}}},
		{"filter": map[string]any{"expiresAt": map[string]any{"before": "soon"}}},
		{"filter": map[string]any{"userId": map[string]any{}}},
	} {
		variables["id"] = f.deployment
		a := f.gql("reader", query, variables)
		require.NotEmpty(t, a.code, "%v", variables)
		require.Nil(t, a.data, "%v", variables)
	}
}

// issueMine creates a personal token over both APIs.
func (f *accessTokenFixture) issueMine(user, frontend string) (answer, answer) {
	f.t.Helper()
	const mutation = `mutation($id: UUID!, $input: CreateMyIngressAccessTokenInput!) { createMyIngressAccessToken(ingressFrontendId: $id, input: $input) { token accessToken { ` + accessTokenFields + ` } } }`
	return f.rest(user, http.MethodPost, "ingress-frontends/"+frontend+"/access-tokens/my", `{}`),
		f.gql(user, mutation, map[string]any{"id": frontend, "input": map[string]any{}})
}

// searchMine lists the personal tokens of the user over both APIs.
func (f *accessTokenFixture) searchMine(user, frontend string) (answer, answer) {
	f.t.Helper()
	const query = `query($id: UUID!) { myIngressAccessTokens(ingressFrontendId: $id) { totalCount items { ` + accessTokenFields + ` } } }`
	return f.rest(user, http.MethodPost, "ingress-frontends/"+frontend+"/access-tokens/my/search", `{}`),
		f.gql(user, query, map[string]any{"id": frontend})
}

func TestServerServesPersonalIngressAccessTokens(t *testing.T) {
	f := newAccessTokenFixture(t)
	general, _ := f.issue("admin", f.deployment, "")
	require.Equal(t, http.StatusCreated, general.status, "code %q", general.code)
	require.Nil(t, general.data["access_token"].(map[string]any)["user_id"])

	restIssued, gqlIssued := f.issueMine("app", f.deployment)
	require.Equal(t, http.StatusCreated, restIssued.status, "code %q", restIssued.code)
	require.Empty(t, gqlIssued.code)
	restMade, gqlMade := restIssued.data["access_token"].(map[string]any), gqlIssued.data["accessToken"].(map[string]any)
	require.NotEmpty(t, restMade["user_id"])
	require.Equal(t, restMade["user_id"], gqlMade["userId"])

	// The issue needs the USE; a frontend that does not exist is refused the same way.
	missing := uuid.Must(uuid.NewV7()).String()
	for _, c := range []struct{ user, frontend string }{
		{"reader", f.deployment}, {"editor", f.deployment}, {"outsider", f.deployment}, {"monitor", f.deployment},
		{"app", f.hidden}, {"app", missing},
	} {
		rest, gql := f.issueMine(c.user, c.frontend)
		f.refused(c.user+" issue", refusal{http.StatusForbidden, "ingress-access-token_create_forbidden"}, rest, gql)
	}

	// The user reads its token; another user of the USE does not.
	id := restMade["id"].(string)
	rest, gql := f.get("app", id)
	require.Equal(t, restMade, rest.data)
	require.Equal(t, restMade, restToken(gql.data))
	rest, gql = f.get("peer", id)
	f.refused("peer get", refusal{http.StatusBadRequest, "ingress-access-token_read_bad-request"}, rest, gql)
	rest, gql = f.purge("peer", id)
	f.refused("peer purge", refusal{http.StatusBadRequest, "ingress-access-token_purge_bad-request"}, rest, gql)

	// The list of a user has its tokens only; a frontend of another target and a missing one
	// answer the same empty page.
	rest, gql = f.searchMine("app", f.deployment)
	require.Equal(t, []string{gqlMade["fieldId"].(string), id}, ids(t, rest))
	require.Equal(t, ids(t, rest), ids(t, gql))
	require.EqualValues(t, 2, rest.data["total_count"])
	require.EqualValues(t, 2, gql.data["totalCount"])
	for _, c := range []struct{ user, frontend string }{{"peer", f.deployment}, {"app", f.hidden}, {"app", missing}} {
		rest, gql = f.searchMine(c.user, c.frontend)
		require.Empty(t, ids(t, rest))
		require.Empty(t, ids(t, gql))
		require.EqualValues(t, 0, rest.data["total_count"])
		require.EqualValues(t, 0, gql.data["totalCount"])
	}

	purged := f.rest("app", http.MethodPost, "ingress-access-tokens/"+id+"/purge", "")
	require.Equal(t, http.StatusOK, purged.status, "code %q", purged.code)
	require.Equal(t, restMade, purged.data)
	purged = f.gql("app", `mutation($id: UUID!) { purgeIngressAccessToken(id: $id) { fieldId } }`, map[string]any{"id": gqlMade["fieldId"]})
	require.Equal(t, gqlMade["fieldId"], purged.data["fieldId"])

	f.noSecrets()
}
