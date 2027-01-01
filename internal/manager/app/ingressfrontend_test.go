package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func (u ingressGatewayGroupUse) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1 AND entity_id = $2`, u.group, u.project.UUID())
	return tag.RowsAffected() > 0, err
}

func (ingressGatewayGroupUse) Conflicts() []row.Conflict { return nil }

// ingressFrontendRows writes the rows of the frontends in the states a test needs.
type ingressFrontendRows struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func (w ingressFrontendRows) scan(sql string, args ...any) uuid.UUID {
	w.t.Helper()
	var id uuid.UUID
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), sql, args...).Scan(&id), sql)
	return id
}

func (w ingressFrontendRows) provision(id entity.RuntimeID, project entity.ProjectID) {
	w.t.Helper()
	require.NoError(w.t, dbtest.InTx(w.t, w.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(w.t.Context(), tx, id, []entity.RuntimeID{project.Runtime()})
	}))
}

// provisionIn puts id in every scope.
func (w ingressFrontendRows) provisionIn(id entity.RuntimeID, scopes ...entity.RuntimeID) {
	w.t.Helper()
	require.NoError(w.t, dbtest.InTx(w.t, w.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(w.t.Context(), tx, id, scopes)
	}))
}

// provisionIngress puts the ingress of the frontend in the project, where its permissions are.
func (w ingressFrontendRows) provisionIngress(frontend string, project entity.ProjectID) {
	w.t.Helper()
	of := w.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, frontend)
	w.provision(entity.RuntimeID{Type: "ingress", UUID: of}, project)
}

type ingressFrontendRow struct {
	target    entity.RuntimeID
	app       *string
	port      *int
	group     uuid.UUID
	subdomain string
	listen    int
	state     string
	reason    *string
}

func (w ingressFrontendRows) add(r ingressFrontendRow) string {
	w.t.Helper()
	backend := w.scan(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ($1, $2) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, app_name, port, ingress_id) SELECT entity_type, entity_id, $3::text, $4::integer, id FROM i RETURNING id`,
		string(r.target.Type), r.target.UUID, r.app, r.port)
	return w.scan(`WITH f AS (
			INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state, failure_reason)
			VALUES ((SELECT ingress_id FROM ingress_backends WHERE id = $1), $2, $3, $4, $5, $6) RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT $2, $3, id FROM f),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT $2, $4, id FROM f)
		SELECT id FROM f`, backend, r.group, r.subdomain, r.listen, r.state, r.reason).String()
}

const ingressFrontendFields = `fieldId ingressId entityType entityId appName targetPort ingressGatewayGroupId ingressGatewayGroupName ingressGatewayGroupPurpose ingressGatewayGroupNetwork subdomain port url state failureReason changedAt createdAt updatedAt ingressGateway { entityId kind executionEnvironmentId } previousAddress { ingressGatewayGroupId ingressGatewayGroupName ingressGatewayGroupPurpose subdomain port }`

// ingressFrontendFixture is a started server with the frontends of two deployments and a session.
// The user reads the project and its targets, not those of the other one, and no ingress until
// readsIngresses. The project may use web.
type ingressFrontendFixture struct {
	t       *testing.T
	pool    *pgxpool.Pool
	base    string
	project entity.ProjectID
	// member is the user of the token `user`.
	member entity.UserID
	// mine is a deployment the user reads and theirs one it does not.
	mine, theirs entity.RuntimeID
	// session has a frontend and the user reads it; theirSession the user does not.
	session, theirSession entity.RuntimeID
	web, vpn              uuid.UUID
	use                   ingressGatewayGroupUse
	// The ids of the frontends: pending and failed of mine, hidden of theirs.
	pending, failed, hidden, ofSession string
}

func newIngressFrontendFixture(t *testing.T) ingressFrontendFixture {
	t.Helper()
	pool := migrationtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	other := seed.NewProject(t, pool, seed.Project{Domain: domain})
	admin := seed.NewUser(t, pool, seed.User{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead},
		{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: member}) + app.APIPrefix
	rows := ingressFrontendRows{t: t, pool: pool}

	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	resourceGroup := rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	deployment := func(name string, in entity.ProjectID) entity.RuntimeID {
		id := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: rows.scan(`INSERT INTO deployments
			(name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, now()) RETURNING id`,
			name, domain.UUID(), in.UUID(), resourceGroup, admin.UUID())}
		rows.provision(id, in)
		return id
	}
	mine, theirs := deployment("mine", project), deployment("theirs", other)
	newSession := func(name string, in entity.ProjectID) entity.RuntimeID {
		id := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
		rows.scan(`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ($1, $5, 'interactive', 0, 1, $2, $3, $4, 'running', 'strict', '{}', 'running', now(), now()) RETURNING id`,
			id.UUID, resourceGroup, in.UUID(), admin.UUID(), name)
		rows.provision(id, in)
		return id
	}
	session, theirSession := newSession("s", project), newSession("t", other)

	group := func(name, purpose, network string) uuid.UUID {
		r := as(t, "admin").do(http.MethodPost, base+"/v2/ingress-gateway-groups",
			`{"name":"`+name+`","purpose":"`+purpose+`","network":"`+network+`","wildcard_domain":"`+name+`.example.com"}`)
		wantStatus(t, name, r, http.StatusCreated)
		return uuid.MustParse(r.body["id"].(string))
	}
	web, vpn := group("web", "public", "external"), group("vpn", "authenticated", "internal")
	use := func(id uuid.UUID) ingressGatewayGroupUse { return ingressGatewayGroupUse{group: id, project: project} }
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, use(web))
		return err
	}))
	port := 8000
	pending := rows.add(ingressFrontendRow{target: mine, port: &port, group: web, subdomain: "a", listen: 443, state: "pending"})
	failed := rows.add(ingressFrontendRow{target: mine, group: vpn, subdomain: "b", listen: 8443, state: "failed", reason: new("no ingress gateway in the cluster")})
	hidden := rows.add(ingressFrontendRow{target: theirs, port: &port, group: web, subdomain: "c", listen: 443, state: "pending"})
	appName := "jupyter"
	ofSession := rows.add(ingressFrontendRow{target: session, app: &appName, group: vpn, subdomain: "d", listen: 9443, state: "applied"})
	return ingressFrontendFixture{
		t: t, pool: pool, base: base, project: project, member: member, mine: mine, theirs: theirs, session: session, theirSession: theirSession, web: web, vpn: vpn, use: use(web),
		pending: pending, failed: failed, hidden: hidden, ofSession: ofSession,
	}
}

// readsIngresses puts the ingresses of the frontends in the projects of their targets and gives
// the user the READ of the ingresses of the project.
func (f ingressFrontendFixture) readsIngresses() {
	f.t.Helper()
	rows := ingressFrontendRows{t: f.t, pool: f.pool}
	other := entity.NewID[entity.ProjectKind](rows.scan(`SELECT project_id FROM deployments WHERE id = $1`, f.theirs.UUID))
	for frontend, project := range map[string]entity.ProjectID{f.pending: f.project, f.failed: f.project, f.ofSession: f.project, f.hidden: other} {
		rows.provisionIngress(frontend, project)
	}
	grantIngressRead(f.t, rows, f.project.Runtime(), f.member)
}

func TestServerServesIngressFrontends(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.readsIngresses()
	pool, base, mine, theirs, web := f.pool, f.base, f.mine, f.theirs, f.web
	pending, failed, hidden, ofSession := f.pending, f.failed, f.hidden, f.ofSession

	text := func(v any) string {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		return string(b)
	}
	gqlDo := func(token, query string, variables map[string]any) reply {
		r := as(t, token).do(http.MethodPost, base+"/admin/gql", text(map[string]any{"query": query, "variables": variables}))
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	data := func(r reply, field string) map[string]any {
		t.Helper()
		require.Nil(t, r.body["errors"], "%v", r.body)
		return r.body["data"].(map[string]any)[field].(map[string]any)
	}
	code := func(r reply) string {
		t.Helper()
		errs, ok := r.body["errors"].([]any)
		require.True(t, ok, "%v", r.body)
		return errs[0].(map[string]any)["extensions"].(map[string]any)["code"].(string)
	}
	ids := func(page any) []string {
		var out []string
		for _, item := range page.(map[string]any)["items"].([]any) {
			out = append(out, item.(map[string]any)["fieldId"].(string))
		}
		return out
	}

	const list = `(filter: $filter, orderBy: [{port: ASC}], limit: $limit) { totalCount items { ` + ingressFrontendFields + ` } }`
	const ofDeployment = `query($id: UUID!, $filter: IngressFrontendFilter, $limit: Int) { deployment(id: $id) { ingressFrontends` + list + ` } }`
	const ofGroup = `query($id: UUID!, $filter: IngressFrontendFilter, $limit: Int) { ingressGatewayGroup(id: $id) { ingressFrontends` + list + ` } }`
	const getQuery = `query($id: UUID!) { ingressFrontend(id: $id) { ` + ingressFrontendFields + ` } }`
	search := func(token, query string, id uuid.UUID, filter map[string]any) map[string]any {
		t.Helper()
		parent := "deployment"
		if query == ofGroup {
			parent = "ingressGatewayGroup"
		}
		return data(gqlDo(token, query, map[string]any{"id": id, "filter": filter}), parent)["ingressFrontends"].(map[string]any)
	}

	// A search of a deployment shows the group of each frontend, its state and why it failed.
	page := search("user", ofDeployment, mine.UUID, nil)
	require.Equal(t, []string{pending, failed}, ids(page))
	require.EqualValues(t, 2, page["totalCount"])
	first, second := page["items"].([]any)[0].(map[string]any), page["items"].([]any)[1].(map[string]any)
	for field, want := range map[string]any{
		"entityType": "deployment", "entityId": mine.UUID.String(), "appName": nil, "targetPort": 8000.0,
		"ingressGatewayGroupId": web.String(), "ingressGatewayGroupName": "web", "ingressGatewayGroupPurpose": "PUBLIC", "ingressGatewayGroupNetwork": "EXTERNAL",
		"subdomain": "a", "port": 443.0, "url": nil, "state": "PENDING", "failureReason": nil,
	} {
		require.Equal(t, want, first[field], field)
	}
	require.Equal(t, "FAILED", second["state"])
	require.Equal(t, "no ingress gateway in the cluster", second["failureReason"])
	require.Equal(t, "AUTHENTICATED", second["ingressGatewayGroupPurpose"])
	require.Equal(t, "INTERNAL", second["ingressGatewayGroupNetwork"])
	require.Nil(t, second["targetPort"])
	require.Equal(t, []string{failed}, ids(search("user", ofDeployment, mine.UUID, map[string]any{"state": map[string]any{"equals": "FAILED"}})))
	limited := data(gqlDo("user", ofDeployment, map[string]any{"id": mine.UUID, "limit": 1}), "deployment")["ingressFrontends"].(map[string]any)
	require.Equal(t, []string{pending}, ids(limited))
	require.EqualValues(t, 2, limited["totalCount"])

	// A get answers a frontend whose ingress the caller reads.
	require.Equal(t, first, data(gqlDo("user", getQuery, map[string]any{"id": pending}), "ingressFrontend"))
	got := data(gqlDo("user", getQuery, map[string]any{"id": ofSession}), "ingressFrontend")
	require.Equal(t, "session", got["entityType"])
	require.Equal(t, "jupyter", got["appName"])
	require.Nil(t, got["targetPort"])

	// Without the READ of the ingress the get is refused as for a missing id, and without the
	// READ of the deployment the search is.
	refused := gqlDo("user", getQuery, map[string]any{"id": hidden})
	missing := gqlDo("user", getQuery, map[string]any{"id": uuid.Must(uuid.NewV7())})
	require.Equal(t, "ingress-frontend_read_bad-request", code(refused))
	require.Equal(t, refused.body, missing.body)
	require.Equal(t, "deployment_read_forbidden", code(gqlDo("user", ofDeployment, map[string]any{"id": theirs.UUID})))

	// A search of a group leaves out the frontends of ingresses the caller may not read.
	visible := search("user", ofGroup, web, nil)
	require.Equal(t, []string{pending}, ids(visible))
	require.EqualValues(t, 1, visible["totalCount"])
	require.Equal(t, []string{pending, hidden}, sortedIDs(ids(search("admin", ofGroup, web, nil))))

	// After the allowed use of the project stops, a superadmin still finds its frontends.
	require.NoError(t, dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.PurgeRelation(t.Context(), graph.New(), tx, f.use)
		return err
	}))
	require.Equal(t, "ingress-gateway-group_read_forbidden", code(gqlDo("user", ofGroup, map[string]any{"id": web})))
	require.Equal(t, []string{pending, hidden}, sortedIDs(ids(search("admin", ofGroup, web, nil))))
	require.Equal(t, "web", data(gqlDo("user", getQuery, map[string]any{"id": pending}), "ingressFrontend")["ingressGatewayGroupName"])
}

func sortedIDs(ids []string) []string {
	slices.Sort(ids)
	return ids
}
