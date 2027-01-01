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
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
)

// namedAuth authenticates the bearer token of a user by its name.
type namedAuth map[string]requestctx.ActorUser

func (a namedAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if actor, ok := a[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]; ok {
		return actor, nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

const accessTokenFields = `fieldId ingressId userId expiresAt createdAt`

// accessTokenFixture holds ingresses of a deployment and of a session in a project, and one of
// a deployment in another project.
type accessTokenFixture struct {
	t    *testing.T
	rows ingressFrontendRows
	// root is the address of the server, where ext_authz is, and base the one of the APIs.
	root, base string
	logs       *logBuffer
	// deployment, session, hidden, addressless and deleting are ingress ids: hidden is of the
	// other project, addressless has no frontend and the deletion of deleting is wanted.
	deployment, session, hidden, addressless, deleting string
	// endingDeployment and endingSession are ingresses whose target has a termination request.
	endingDeployment, endingSession string
	// group is an authenticated group, whose component token is accessTokenComponent.
	group   uuid.UUID
	project entity.ProjectID
	admin   entity.UserID
	users   map[string]entity.UserID
	auth    namedAuth
	// secrets are the secret parts of the issued tokens and answers the bodies of every
	// answer that is not an issue.
	secrets []string
	answers []string
}

const accessTokenComponent = "component-token-of-access-tokens"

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

const createTokenMutation = `mutation($id: UUID!, $input: CreateIngressAccessTokenInput!) { createIngressAccessToken(ingressId: $id, input: $input) { token accessToken { ` + accessTokenFields + ` } } }`

// issue creates a token over both APIs. An empty expiry leaves it out.
func (f *accessTokenFixture) issue(user, ingressID, expires string) (answer, answer) {
	f.t.Helper()
	body, input := `{}`, map[string]any{}
	if expires != "" {
		body, input = `{"expires_at":"`+expires+`"}`, map[string]any{"expiresAt": expires}
	}
	return f.rest(user, http.MethodPost, "ingresses/"+ingressID+"/access-tokens", body),
		f.gql(user, createTokenMutation, map[string]any{"id": ingressID, "input": input})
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

// search lists the tokens of an ingress over both APIs. filter and orderBy are GraphQL
// values; the REST body has the same values with the REST names.
func (f *accessTokenFixture) search(user, ingressID string, filter, orderBy any) (answer, answer) {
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
	rest := f.rest(user, http.MethodPost, "ingresses/"+ingressID+"/access-tokens/search", snake.Replace(string(raw)))
	const query = `query($id: UUID!, $filter: IngressAccessTokenFilter, $orderBy: [IngressAccessTokenOrderBy!]) { ingress(id: $id) { accessTokens(filter: $filter, orderBy: $orderBy) { totalCount items { ` + accessTokenFields + ` } } } }`
	gql := f.gql(user, query, map[string]any{"id": ingressID, "filter": filter, "orderBy": orderBy})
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
	return map[string]any{"id": m["fieldId"], "ingress_id": m["ingressId"], "user_id": m["userId"], "expires_at": m["expiresAt"], "created_at": m["createdAt"]}
}

func newAccessTokenFixture(t *testing.T) *accessTokenFixture {
	t.Helper()
	logs, _ := captureLogs(t)
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	other := seed.NewProject(t, pool, seed.Project{Domain: domain})
	users := map[string]entity.UserID{}
	auth := namedAuth{}
	for name, role := range map[string]rbac.SystemRole{
		"admin": rbac.Superadmin, "monitor": rbac.Monitor, "editor": rbac.User, "reader": rbac.User, "outsider": rbac.User, "targeter": rbac.User,
	} {
		users[name] = seed.NewUser(t, pool, seed.User{Domain: domain})
		auth[name] = requestctx.ActorUser{ID: users[name], Role: role}
	}
	grants := func(user string, types []entity.Type, perms ...rbac.Permission) {
		g := []seed.Grant{{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead}}
		for _, perm := range perms {
			for _, typ := range types {
				g = append(g, seed.Grant{On: typ, Perm: perm})
			}
		}
		seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{users[user]}, Grants: g})
	}
	ofIngress := []entity.Type{ingress.Kind{}.Type()}
	grants("editor", ofIngress, rbac.PermissionRead, rbac.PermissionUpdate)
	grants("reader", ofIngress, rbac.PermissionRead)
	// targeter has every permission on the targets and none on the ingresses.
	grants("targeter", []entity.Type{entity.DeploymentKind{}.Type(), entity.SessionKind{}.Type()},
		rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionHardDelete)
	f := &accessTokenFixture{t: t, logs: logs, project: project, admin: users["admin"], users: users, auth: auth, rows: ingressFrontendRows{t: t, pool: pool}}
	f.root = startedServerAs(t, pool, auth)
	f.base = f.root + app.APIPrefix

	profile := f.rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := f.rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	deployment := func(name string, in entity.ProjectID) entity.RuntimeID {
		id := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: f.rows.scan(`INSERT INTO deployments
			(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, now()) RETURNING id`,
			name, domain.UUID(), in.UUID(), resourceGroup, users["admin"].UUID())}
		f.rows.provision(id, in)
		return id
	}
	session := func() entity.RuntimeID {
		id := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
		require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
			// The rows the session refers to are left out.
			if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id,
					state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES ($1, 's-' || gen_random_uuid(), 'interactive', 0, 1, $2, $3, $4, 'running', 'strict', '{}', 'running', now(), now())`,
				id.UUID, resourceGroup, project.UUID(), users["admin"].UUID())
			return err
		}))
		f.rows.provision(id, project)
		return id
	}

	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateway-groups", `{"name":"web","purpose":"authenticated","network":"external","wildcard_domain":"web.example.com"}`)
	wantStatus(t, "group", r, http.StatusCreated)
	f.group = uuid.MustParse(r.body["id"].(string))
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, ingressGatewayGroupUse{group: f.group, project: project})
		return err
	}))
	subdomain := 'a'
	// add makes an ingress of the target with one address and returns its id.
	add := func(target entity.RuntimeID, in entity.ProjectID) string {
		row := ingressFrontendRow{target: target, group: f.group, subdomain: string(subdomain), listen: 443, state: "applied"}
		if target.Type == (entity.SessionKind{}).Type() {
			row.app = new("jupyter")
		} else {
			row.port = new(8000)
		}
		subdomain++
		id := f.ingressOf(f.rows.add(row))
		f.rows.provision(entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: uuid.MustParse(id)}, in)
		return id
	}
	f.deployment = add(deployment("mine", project), project)
	f.session = add(session(), project)
	f.hidden = add(deployment("theirs", other), other)
	f.addressless = add(deployment("addressless", project), project)
	f.exec(`DELETE FROM ingress_frontends WHERE ingress_id = $1`, f.addressless)
	f.deleting = add(deployment("deleting", project), project)
	f.exec(`UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, f.deleting)
	ending := deployment("ending", project)
	f.endingDeployment = add(ending, project)
	f.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, ending.UUID)
	endingSession := session()
	f.endingSession = add(endingSession, project)
	f.exec(`UPDATE sessions SET desired_state = 'terminated' WHERE id = $1`, endingSession.UUID)
	return f
}

func (f *accessTokenFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.rows.pool.Exec(f.t.Context(), sql, args...)
	require.NoError(f.t, err, sql)
}

// insert writes a token the API cannot make: an expired one, or one without an expiry, which
// only a dependency of a deployment group refers to.
func (f *accessTokenFixture) insert(ingressID string, expires *time.Time, referred bool) string {
	f.t.Helper()
	sum := sha256.Sum256([]byte(uuid.Must(uuid.NewV7()).String()))
	if !referred {
		return f.rows.scan(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at)
			VALUES ($1, $2, $3) RETURNING id`, ingressID, sum[:], expires).String()
	}
	return f.rows.scan(`WITH g AS (
			INSERT INTO deployment_groups (project_id, owner_id, name, state) VALUES ($1, $2, 'g', 'ready') RETURNING id
		), c AS (
			INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
			SELECT g.id, n.name, 'deployment', gen_random_uuid(), '{}', 'waiting' FROM g, (VALUES ('a'), ('b')) n (name)
			RETURNING id, name
		), d AS (
			INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
			SELECT a.id, b.id, uuid_generate_v7() FROM c a, c b WHERE a.name = 'a' AND b.name = 'b'
			RETURNING access_token_id
		)
		INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at)
		SELECT d.access_token_id, $3, $4, $5 FROM d RETURNING id`, f.project.UUID(), f.admin.UUID(), ingressID, sum[:], expires).String()
}

// ingressOf is the id of the ingress of a frontend.
func (f *accessTokenFixture) ingressOf(frontend string) string {
	f.t.Helper()
	return f.rows.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, frontend).String()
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

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerServesIngressAccessTokens(t *testing.T) {
	f := newAccessTokenFixture(t)
	day := 24 * time.Hour
	at := func(d time.Duration) string {
		return time.Now().Add(d).UTC().Truncate(time.Second).Format(time.RFC3339)
	}

	for _, of := range []string{f.deployment, f.session, f.addressless} {
		// An issue without an expiry gives 90 days, and a get has neither the text nor the hash.
		restIssued, gqlIssued := f.issue("editor", of, "")
		require.Equal(t, http.StatusCreated, restIssued.status, "code %q", restIssued.code)
		require.Empty(t, gqlIssued.code)
		restMade, gqlMade := restIssued.data["access_token"].(map[string]any), gqlIssued.data["accessToken"].(map[string]any)
		for _, made := range []map[string]any{restMade, restToken(gqlMade)} {
			expires, err := time.Parse(time.RFC3339, made["expires_at"].(string))
			require.NoError(t, err)
			require.WithinDuration(t, time.Now().Add(90*day), expires, time.Hour)
			require.Equal(t, of, made["ingress_id"])
		}
		for _, user := range []string{"editor", "reader", "monitor"} {
			rest, gql := f.get(user, restMade["id"].(string))
			require.Equal(t, restMade, rest.data, user)
			require.Equal(t, restMade, restToken(gql.data), user)
		}
		rest, gql := f.search("reader", of, nil, nil)
		require.Equal(t, []string{gqlMade["fieldId"].(string), restMade["id"].(string)}, ids(t, rest))
		require.Equal(t, ids(t, rest), ids(t, gql))
		require.Equal(t, restMade, rest.data["items"].([]any)[1])
		require.EqualValues(t, 2, rest.data["total_count"])
		require.EqualValues(t, 2, gql.data["totalCount"])

		// An expiry that is named is kept.
		named := at(10 * day)
		restIssued, gqlIssued = f.issue("admin", of, named)
		require.Equal(t, http.StatusCreated, restIssued.status, "code %q", restIssued.code)
		require.Empty(t, gqlIssued.code)
		require.Equal(t, restIssued.data["access_token"].(map[string]any)["expires_at"], gqlIssued.data["accessToken"].(map[string]any)["expiresAt"])
	}
	for _, field := range []string{"token", "tokenHash"} {
		a := f.gql("admin", `{ ingressAccessToken(id: "`+uuid.Must(uuid.NewV7()).String()+`") { `+field+` } }`, nil)
		require.Equal(t, http.StatusUnprocessableEntity, a.status, field)
	}

	// An expiry that is past or more than the maximum of 365 days away is refused.
	for _, expires := range []string{at(-time.Hour), at(366 * day)} {
		rest, gql := f.issue("editor", f.deployment, expires)
		f.refused(expires, refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, rest, gql)
	}

	// The next issue follows an update of the maximum.
	updated := f.rest("admin", http.MethodPatch, "global-settings", `{"max_access_token_lifetime_days":30}`)
	require.Equal(t, http.StatusOK, updated.status, "code %q", updated.code)
	lowered, loweredGQL := f.issue("editor", f.deployment, at(31*day))
	f.refused("issue over the updated maximum", refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, lowered, loweredGQL)
	updated = f.rest("admin", http.MethodPatch, "global-settings", `{"max_access_token_lifetime_days":365}`)
	require.Equal(t, http.StatusOK, updated.status, "code %q", updated.code)

	// The permission is decided before the expiry: an issue without it is forbidden, not a bad
	// request.
	over, overGQL := f.issue("reader", f.deployment, at(366*day))
	f.refused("reader issue over the maximum", refusal{http.StatusForbidden, "ingress-access-token_create_forbidden"}, over, overGQL)

	// With the READ of the ingress only the issue is forbidden. Without it an ingress answers as
	// one that does not exist, and so does a token: every permission on the target is no help.
	missing := uuid.Must(uuid.NewV7()).String()
	for _, user := range []string{"reader", "monitor"} {
		rest, gql := f.issue(user, f.deployment, "")
		f.refused(user+" issue", refusal{http.StatusForbidden, "ingress-access-token_create_forbidden"}, rest, gql)
	}
	restIssued, gqlIssued := f.issue("admin", f.hidden, "")
	require.Empty(t, gqlIssued.code)
	hidden := restIssued.data["access_token"].(map[string]any)["id"].(string)
	restIssued, gqlIssued = f.issue("admin", f.deployment, "")
	require.Empty(t, gqlIssued.code)
	mine := restIssued.data["access_token"].(map[string]any)["id"].(string)
	same := func(step, code string, do func(id string) (answer, answer), id string) {
		rest, gql := do(id)
		f.refused(step, refusal{http.StatusBadRequest, code}, rest, gql)
		noRest, noGQL := do(missing)
		f.refused(step+" missing", refusal{http.StatusBadRequest, code}, noRest, noGQL)
		require.Equal(t, rest.data["msg"], noRest.data["msg"], step)
	}
	for user, of := range map[string]string{"editor": f.hidden, "targeter": f.deployment, "outsider": f.session} {
		same(user+" issue", "ingress-access-token_create_bad-request", func(id string) (answer, answer) { return f.issue(user, id, "") }, of)
		// The search of GraphQL is under the get of the ingress, which refuses first.
		for _, id := range []string{of, missing} {
			rest, gql := f.search(user, id, nil, nil)
			require.Equal(t, http.StatusBadRequest, rest.status, user)
			require.Equal(t, "ingress-access-token_search_bad-request", rest.code, user)
			require.Equal(t, "ingress_read_forbidden", gql.code, user)
		}
	}
	for user, token := range map[string]string{"editor": hidden, "targeter": mine, "outsider": mine} {
		same(user+" get", "ingress-access-token_read_bad-request", func(id string) (answer, answer) { return f.get(user, id) }, token)
		same(user+" purge", "ingress-access-token_purge_bad-request", func(id string) (answer, answer) { return f.purge(user, id) }, token)
	}
	rest, gql := f.issue("admin", missing, "")
	f.refused("issue on a missing ingress", refusal{http.StatusNotFound, "ingress-access-token_create_not-found"}, rest, gql)

	// An ingress being deleted and one whose target is being terminated take no token.
	for name, of := range map[string]string{"deleting": f.deleting, "ending deployment": f.endingDeployment, "ending session": f.endingSession} {
		for _, user := range []string{"editor", "admin"} {
			rest, gql = f.issue(user, of, "")
			f.refused(name, refusal{http.StatusConflict, "ingress-access-token_create_conflict"}, rest, gql)
		}
	}
	// Their tokens are read and purged.
	old := f.insert(f.deleting, new(time.Now().Add(day)), false)
	rest, gql = f.search("reader", f.deleting, nil, nil)
	require.Equal(t, []string{old}, ids(t, rest))
	require.Equal(t, []string{old}, ids(t, gql))
	require.Equal(t, http.StatusOK, f.rest("editor", http.MethodPost, "ingress-access-tokens/"+old+"/purge", "").status)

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

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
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
	page := f.rest("reader", http.MethodPost, "ingresses/"+f.deployment+"/access-tokens/search", `{"limit":1,"offset":1}`)
	require.Equal(t, []string{sooner}, ids(t, page))
	require.EqualValues(t, 4, page.data["total_count"])
	page = f.gql("reader", `query($id: UUID!) { ingress(id: $id) { accessTokens(limit: 1, offset: 1) { totalCount items { fieldId } } } }`, map[string]any{"id": f.deployment})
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
		a := f.rest("reader", http.MethodPost, "ingresses/"+f.deployment+"/access-tokens/search", body)
		require.Equal(t, http.StatusBadRequest, a.status, body)
	}
	const query = `query($id: UUID!, $filter: IngressAccessTokenFilter, $orderBy: [IngressAccessTokenOrderBy!]) { ingress(id: $id) { accessTokens(filter: $filter, orderBy: $orderBy) { totalCount } } }`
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

// A token is valid on each address of its ingress, on no address of another one, and stays when
// an address is released.
//
//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerAcceptsAnIngressTokenOnEachAddress(t *testing.T) {
	f := newAccessTokenFixture(t)
	vpn := f.rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ('vpn', 'authenticated', 'external', 'vpn.example.com') RETURNING id`)
	environment := f.rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	hash := sha256.Sum256([]byte(accessTokenComponent))
	for _, group := range []uuid.UUID{f.group, vpn} {
		gateway := f.rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind)
			VALUES ($1, $2, 'fake') RETURNING id`, group, environment)
		f.exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`, gateway, hash[:])
	}
	first := f.rows.scan(`SELECT id FROM ingress_frontends WHERE ingress_id = $1`, f.deployment).String()
	f.rows.address(first, vpn, "second")
	restIssued, gqlIssued := f.issue("editor", f.deployment, "")
	require.Equal(t, http.StatusCreated, restIssued.status, "code %q", restIssued.code)
	require.Empty(t, gqlIssued.code)
	tokens := map[string]string{"REST": restIssued.data["token"].(string), "GraphQL": gqlIssued.data["token"].(string)}

	check := func(step, host string, status int) {
		t.Helper()
		for api, token := range tokens {
			got := sendAppRequest(t, f.root, appRequest{
				host: host, path: "/", component: accessTokenComponent, authorization: []string{"Bearer " + token},
			})
			require.Equal(t, status, got.status, "%s, token of %s", step, api)
		}
	}
	// The hosts are those of the fixture: a is of the deployment, b of the session.
	check("the first address", "a.web.example.com", http.StatusOK)
	check("the second address", "second.vpn.example.com", http.StatusOK)
	check("another ingress", "b.web.example.com", http.StatusUnauthorized)

	released, err := workerreleasedfrontend.New(f.rows.pool, noWake{})
	require.NoError(t, err)
	f.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, first)
	require.NoError(t, released.Remove(t.Context(), entity.NewFieldID[ingressfrontend.Kind](uuid.MustParse(first))))
	check("the released address", "a.web.example.com", http.StatusUnauthorized)
	check("the remaining address", "second.vpn.example.com", http.StatusOK)
	for api, token := range tokens {
		require.False(t, strings.Contains(f.logs.String(), token), "the log has the token of %s", api)
	}
}
