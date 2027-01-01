package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
)

// deploymentGroupFixture is a group "svc" of a deployment component "web" and a model component
// "model", both made, and a second group "alpha". The dependency of "model" on "web" has a
// token. The superadmin owns "svc" and the user "owner" owns "alpha".
type deploymentGroupFixture struct {
	t       *testing.T
	rows    ingressFrontendRows
	base    string
	project entity.ProjectID
	users   map[string]entity.UserID
	world   *deploymentstoretest.World
	svc     string
	alpha   string
	web     string
	model   string
	// secrets are the texts no answer, log or audit record holds, and answers the bodies of
	// every answer.
	logs    *logBuffer
	secrets []string
	answers []string
}

func newDeploymentGroupFixture(t *testing.T) *deploymentGroupFixture {
	t.Helper()
	logs, _ := captureLogs(t)
	pool := migrationtest.New(t)
	rows := ingressFrontendRows{t: t, pool: pool}
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, pool, domain.UUID(), project.UUID())
	f := &deploymentGroupFixture{t: t, rows: rows, project: project, users: map[string]entity.UserID{}, logs: logs}
	auth := namedAuth{}
	for name, role := range map[string]rbac.SystemRole{
		"admin": rbac.Superadmin, "monitor": rbac.Monitor, "reader": rbac.User, "grouponly": rbac.User, "owner": rbac.User, "writer": rbac.User,
	} {
		f.users[name] = seed.NewUser(t, pool, seed.User{Domain: domain})
		auth[name] = requestctx.ActorUser{ID: f.users[name], Role: role}
	}
	groupRead := seed.Grant{On: deploymentgroup.Kind{}.Type(), Perm: rbac.PermissionRead}
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{f.users["reader"]}, Grants: []seed.Grant{
		groupRead,
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{f.users["grouponly"]}, Grants: []seed.Grant{groupRead}})
	// The search of one's own groups needs the READ in one's own user scope.
	for _, name := range []string{"reader", "owner"} {
		seed.NewRole(t, pool, seed.Role{Scope: f.users[name].Runtime(), Users: []entity.UserID{f.users[name]}, Grants: []seed.Grant{groupRead}})
	}

	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	world := &deploymentstoretest.World{
		Pool: pool, Project: project.UUID(),
		Group:   rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile),
		Variant: rows.scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', '{}') RETURNING id`),
	}
	f.world = world
	request := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	admin := requestctx.ActorUser{ID: f.users["admin"], Role: rbac.Superadmin}
	ctx := requestctx.WithActor(request, requestctx.UserActor(admin, admin))
	store := deploymentstoretest.New(t, pool)
	model := world.ModelComponent(t, "model", "web")
	web := world.PlainComponent(t, "web", []int32{8000})
	web.Create.Revision.Environ = json.RawMessage(`{"SPEC_ONLY":"environ-of-the-spec"}`)
	create := func(ctx context.Context, name string, files map[string]deployment.ModelFile, c ...deployment.DeploymentGroupComponentInput) deployment.DeploymentGroup {
		g, err := store.CreateDeploymentGroup(ctx, world.GroupOf(t, name, c...), files)
		require.NoError(t, err)
		return g
	}
	svc := create(ctx, "svc", map[string]deployment.ModelFile{"model": {Asked: true}}, web, model)
	f.svc = svc.ID.String()
	// The superadmin creates the second group as the user "owner", who then owns it.
	owned := requestctx.WithActor(request, requestctx.UserActor(admin, requestctx.ActorUser{ID: f.users["owner"], Role: rbac.Superadmin}))
	f.alpha = create(owned, "alpha", nil, world.PlainComponent(t, "db", nil)).ID.String()

	// The worker makes the deployments and the token of the dependency.
	plain := web.Create
	plain.Name = "made-web"
	d, err := store.Create(ctx, plain)
	require.NoError(t, err)
	m, err := store.CreateModel(ctx, world.ModelInput(t), deployment.ModelFile{Asked: true})
	require.NoError(t, err)
	f.web, f.model = d.ID.String(), m.ID.String()
	for name, id := range map[string]uuid.UUID{"web": d.ID.UUID(), "model": m.ID.UUID()} {
		f.exec(`UPDATE deployment_group_components SET deployment_id = $3, state = 'created' WHERE deployment_group_id = $1 AND name = $2`, svc.ID.UUID(), name, id)
	}
	sum := sha256.Sum256([]byte("secret-of-the-dependency"))
	token := rows.scan(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at)
		SELECT id, $2, now() + interval '1 day' FROM ingresses WHERE entity_id = $1 RETURNING id`, d.ID.UUID(), sum[:])
	f.exec(`UPDATE deployment_group_dependencies SET access_token_id = $1, token = 'stored-token-of-the-dependency'`, token)
	f.secrets = []string{
		"secret-of-the-dependency", "stored-token-of-the-dependency", "environ-of-the-spec", token.String() + ".",
		hex.EncodeToString(sum[:]), base64.StdEncoding.EncodeToString(sum[:]), base64.RawURLEncoding.EncodeToString(sum[:]),
	}
	f.base = startedServerAs(t, pool, auth) + app.APIPrefix
	// A share with a user goes to its personal project, which a user made through the API has.
	// "outsider" reads the groups shared into that project and nothing else.
	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/users",
		`{"domain_id":"`+domain.String()+`","email":"outsider@example.com","username":"outsider","password":"Password-of-outsider-1!"}`)
	wantStatus(t, "user", r, http.StatusCreated)
	outsider := entity.NewID[entity.UserKind](uuid.MustParse(r.body["id"].(string)))
	f.users["outsider"], auth["outsider"] = outsider, requestctx.ActorUser{ID: outsider, Role: rbac.User}
	personal := entity.NewID[entity.ProjectKind](rows.scan(`SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, outsider.UUID()))
	seed.NewRole(t, pool, seed.Role{Scope: personal.Runtime(), Users: []entity.UserID{outsider}, Grants: []seed.Grant{groupRead}})
	return f
}

func (f *deploymentGroupFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.rows.pool.Exec(f.t.Context(), sql, args...)
	require.NoError(f.t, err, sql)
}

func (f *deploymentGroupFixture) rest(user, method, path, body string) answer {
	f.t.Helper()
	r := as(f.t, user).do(method, f.base+"/v2/"+path, body)
	f.note(r.body)
	out := answer{status: r.status, data: r.body}
	out.code, _ = r.body["error_code"].(string)
	return out
}

// gql runs one operation and returns the value of its root field.
func (f *deploymentGroupFixture) gql(user, query string, variables map[string]any) answer {
	f.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	require.NoError(f.t, err)
	r := as(f.t, user).do(http.MethodPost, f.base+"/admin/gql", string(body))
	f.note(r.body)
	out := answer{status: r.status}
	if errs, ok := r.body["errors"].([]any); ok {
		ext, _ := errs[0].(map[string]any)["extensions"].(map[string]any)
		out.code, _ = ext["code"].(string)
		return out
	}
	for _, v := range r.body["data"].(map[string]any) {
		out.data, _ = v.(map[string]any)
	}
	return out
}

func (f *deploymentGroupFixture) note(body map[string]any) {
	f.t.Helper()
	text, err := json.Marshal(body)
	require.NoError(f.t, err)
	f.answers = append(f.answers, string(text))
}

// noSecrets checks that no token, hash or spec of a component is in an answer, the logs or
// the audit records.
func (f *deploymentGroupFixture) noSecrets() {
	f.t.Helper()
	var audit string
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT COALESCE(string_agg(t::text, E'\n'), '') FROM audit_logs t`).Scan(&audit))
	places := map[string]string{"answers": strings.Join(f.answers, "\n"), "logs": f.logs.String(), "audit": audit}
	for name, text := range places {
		for i, secret := range f.secrets {
			require.False(f.t, strings.Contains(text, secret), "the %s hold the secret %d", name, i)
		}
	}
}

const deploymentGroupFields = `id: entityId name projectId ownerId creatorId desiredState state dependencyTimeoutSeconds stateChangedAt createdAt updatedAt terminatedAt
	components { name kind state deploymentId modelDeploymentId dependsOn createdAt deployment { entityId } modelDeployment { entityId } }
	project { entityId } owner { entityId } creator { entityId }`

func (f *deploymentGroupFixture) getQuery(user, id string) answer {
	f.t.Helper()
	return f.gql(user, `query($id: UUID!) { deploymentGroup(id: $id) { `+deploymentGroupFields+` } }`, map[string]any{"id": id})
}

func (f *deploymentGroupFixture) components(a answer) []map[string]any {
	f.t.Helper()
	require.Empty(f.t, a.code)
	out := []map[string]any{}
	for _, c := range a.data["components"].([]any) {
		out = append(out, c.(map[string]any))
	}
	return out
}

//nolint:paralleltest // newDeploymentGroupFixture replaces the default logger
func TestServerReadsDeploymentGroups(t *testing.T) {
	f := newDeploymentGroupFixture(t)

	for _, user := range []string{"admin", "monitor", "reader", "grouponly"} {
		rest := f.rest(user, http.MethodGet, "deployment-groups/"+f.svc, "")
		require.Equal(t, http.StatusOK, rest.status, "%s: %v", user, rest.data)
		require.Equal(t, "svc", rest.data["name"], user)
		require.Equal(t, "creating", rest.data["state"], user)
		web := rest.data["components"].([]any)[0].(map[string]any)
		model := rest.data["components"].([]any)[1].(map[string]any)
		require.Equal(t, f.web, web["deployment_id"], user)
		require.Nil(t, web["model_deployment_id"], user)
		require.Equal(t, f.model, model["model_deployment_id"], user)
		require.Equal(t, []any{"web"}, model["depends_on"], user)

		gql := f.getQuery(user, f.svc)
		components := f.components(gql)
		require.Equal(t, f.web, components[0]["deploymentId"], user)
		require.Nil(t, components[0]["modelDeployment"], user)
		require.Equal(t, f.model, components[1]["modelDeploymentId"], user)
		if user == "grouponly" {
			// Without the READ of the deployments the links are empty.
			require.Nil(t, components[0]["deployment"], user)
			require.Nil(t, components[1]["modelDeployment"], user)
			continue
		}
		require.Equal(t, map[string]any{"entityId": f.web}, components[0]["deployment"], user)
		require.Equal(t, map[string]any{"entityId": f.model}, components[1]["modelDeployment"], user)
	}

	// A group that is not made yet has no deployment to link.
	alpha := f.components(f.getQuery("admin", f.alpha))
	require.Nil(t, alpha[0]["deployment"])

	missing := uuid.Must(uuid.NewV7()).String()
	for _, c := range []struct {
		user, id string
		status   int
		code     string
	}{
		{"outsider", f.svc, http.StatusForbidden, "deployment-group_read_forbidden"},
		{"outsider", missing, http.StatusForbidden, "deployment-group_read_forbidden"},
		{"admin", missing, http.StatusNotFound, "deployment-group_read_not-found"},
	} {
		rest := f.rest(c.user, http.MethodGet, "deployment-groups/"+c.id, "")
		require.Equal(t, c.status, rest.status, "%s: %v", c.user, rest.data)
		require.Equal(t, c.code, rest.code, c.user)
		require.Equal(t, c.code, f.getQuery(c.user, c.id).code, c.user)
	}

	// The relay id resolves the same node.
	id := f.gql("reader", `query($id: UUID!) { deploymentGroup(id: $id) { id } }`, map[string]any{"id": f.svc}).data["id"]
	node := f.gql("reader", `query($id: ID!) { node(id: $id) { ... on DeploymentGroup { name } } }`, map[string]any{"id": id})
	require.Equal(t, "svc", node.data["name"])

	// No field of an answer is a token.
	for _, field := range []string{"token", "accessToken", "tokenHash", "environ", "spec"} {
		a := f.gql("admin", `query($id: UUID!) { deploymentGroup(id: $id) { components { `+field+` } } }`, map[string]any{"id": f.svc})
		require.Equal(t, http.StatusUnprocessableEntity, a.status, field)
	}

	// A share of the group names it, and its recipient reads it.
	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"deployment_group","target_entity_id":"`+f.svc+`","permissions":["read"],"recipient":{"user_id":"`+f.users["outsider"].String()+`"}}`)
	wantStatus(t, "share", r, http.StatusCreated)
	share := r.body["id"].(string)
	wantStatus(t, "accept", as(t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares/"+share+"/accept", ""), http.StatusOK)
	target := f.gql("admin", `query($id: UUID!) { entityShare(id: $id) { targetEntity { ... on DeploymentGroup { entityId } } } }`, map[string]any{"id": share})
	require.Equal(t, map[string]any{"entityId": f.svc}, target.data["targetEntity"])
	require.Equal(t, http.StatusOK, f.rest("outsider", http.MethodGet, "deployment-groups/"+f.svc, "").status)

	f.noSecrets()
}

//nolint:paralleltest // newDeploymentGroupFixture replaces the default logger
func TestServerSearchesDeploymentGroups(t *testing.T) {
	f := newDeploymentGroupFixture(t)
	page := `query($filter: AdminDeploymentGroupFilter, $orderBy: [DeploymentGroupOrderBy!], $limit: Int, $offset: Int) {
		adminDeploymentGroups(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) { totalCount items { ` + deploymentGroupFields + ` } } }`
	scoped := `query($scope: DeploymentGroupScope!, $filter: ScopedDeploymentGroupFilter) {
		scopedDeploymentGroups(scope: $scope, filter: $filter) { totalCount items { ` + deploymentGroupFields + ` } } }`
	my := `query($filter: ScopedDeploymentGroupFilter) { myDeploymentGroups(filter: $filter) { totalCount items { ` + deploymentGroupFields + ` } } }`
	project := map[string]any{"scope": map[string]any{"projectIds": []any{f.project.String()}}}
	restScope := `{"scope":{"project_ids":["` + f.project.String() + `"]}}`
	both := []string{f.alpha, f.svc}

	check := func(step string, rest, gql answer, total int, want []string) {
		t.Helper()
		require.ElementsMatch(t, want, ids(t, rest), "%s: REST", step)
		require.ElementsMatch(t, want, ids(t, gql), "%s: GraphQL", step)
		require.EqualValues(t, total, rest.data["total_count"], "%s: REST total", step)
		require.EqualValues(t, total, gql.data["totalCount"], "%s: GraphQL total", step)
	}
	for _, user := range []string{"admin", "monitor"} {
		check(user+" admin", f.rest(user, http.MethodPost, "deployment-groups/search", `{}`), f.gql(user, page, nil), 2, both)
	}
	for _, user := range []string{"admin", "monitor", "reader", "grouponly"} {
		check(user+" scoped", f.rest(user, http.MethodPost, "deployment-groups/scoped/search", restScope), f.gql(user, scoped, project), 2, both)
	}
	// The search of one's own groups answers those the caller owns.
	for _, c := range []struct {
		user string
		want []string
	}{{"admin", []string{f.svc}}, {"owner", []string{f.alpha}}, {"monitor", []string{}}, {"reader", []string{}}} {
		check(c.user+" my", f.rest(c.user, http.MethodPost, "deployment-groups/my/search", `{}`), f.gql(c.user, my, nil), len(c.want), c.want)
	}

	for _, c := range []struct{ step, user, path, body, query string }{
		{"reader", "reader", "deployment-groups/search", `{}`, page},
		{"outsider", "outsider", "deployment-groups/search", `{}`, page},
		{"outsider scoped", "outsider", "deployment-groups/scoped/search", restScope, scoped},
		// Neither has a role in its own user scope.
		{"grouponly my", "grouponly", "deployment-groups/my/search", `{}`, my},
		{"outsider my", "outsider", "deployment-groups/my/search", `{}`, my},
	} {
		rest := f.rest(c.user, http.MethodPost, c.path, c.body)
		require.Equal(t, http.StatusForbidden, rest.status, "%s: %v", c.step, rest.data)
		var variables map[string]any
		if c.query == scoped {
			variables = project
		}
		require.NotEmpty(t, f.gql(c.user, c.query, variables).code, c.step)
	}

	// The filter, the order and the page are those of the request.
	rest := f.rest("admin", http.MethodPost, "deployment-groups/search",
		`{"filter":{"OR":[{"name":{"equals":"svc"}},{"name":{"equals":"none"}}],"state":{"in":["creating"]}}}`)
	gql := f.gql("admin", page, map[string]any{"filter": map[string]any{
		"OR": []any{map[string]any{"name": map[string]any{"equals": "svc"}}, map[string]any{"name": map[string]any{"equals": "none"}}}, "state": map[string]any{"in": []any{"CREATING"}},
	}})
	check("filtered", rest, gql, 1, []string{f.svc})
	rest = f.rest("reader", http.MethodPost, "deployment-groups/scoped/search",
		`{"scope":{"project_ids":["`+f.project.String()+`"]},"filter":{"NOT":[{"name":{"equals":"svc"}}]}}`)
	gql = f.gql("reader", scoped, map[string]any{"scope": project["scope"], "filter": map[string]any{"NOT": []any{map[string]any{"name": map[string]any{"equals": "svc"}}}}})
	check("scoped filtered", rest, gql, 1, []string{f.alpha})
	rest = f.rest("admin", http.MethodPost, "deployment-groups/search", `{"order_by":[{"created_at":"asc"}],"limit":1,"offset":1}`)
	gql = f.gql("admin", page, map[string]any{"orderBy": []any{map[string]any{"createdAt": "ASC"}}, "limit": 1, "offset": 1})
	check("second page by creation", rest, gql, 2, []string{f.alpha})

	f.noSecrets()
}
