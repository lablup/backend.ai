package app_test

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
)

const ingressTypeName = "Ingress"

const ingressFields = `entityId targetEntityType targetEntityId appName targetPort frontends { ` + ingressFrontendFields + ` }`

// grantIngressRead gives user a role in scope with the READ of ingresses and nothing else.
func grantIngressRead(t *testing.T, w ingressFrontendRows, scope entity.RuntimeID, user entity.UserID) {
	t.Helper()
	seed.NewRole(t, w.pool, seed.Role{Scope: scope, Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: ingress.Kind{}.Type(), Perm: rbac.PermissionRead},
	}})
}

// ingressClient reads ingresses over both APIs.
type ingressClient struct {
	t    *testing.T
	base string
}

func (c ingressClient) rest(token string, id uuid.UUID) reply {
	c.t.Helper()
	return as(c.t, token).do(http.MethodGet, c.base+"/v2/ingresses/"+id.String(), "")
}

func (c ingressClient) gql(token, query string, variables map[string]any) reply {
	c.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	require.NoError(c.t, err)
	r := as(c.t, token).do(http.MethodPost, c.base+"/admin/gql", string(body))
	wantStatus(c.t, query, r, http.StatusOK)
	return r
}

func (c ingressClient) get(token string, id uuid.UUID) reply {
	c.t.Helper()
	return c.gql(token, `query($id: UUID!) { ingress(id: $id) { `+ingressFields+` } }`, map[string]any{"id": id})
}

// read is the ingress of id as GraphQL answers it, after it was compared with REST.
func (c ingressClient) read(token string, id uuid.UUID) map[string]any {
	c.t.Helper()
	got := c.get(token, id)
	require.Nil(c.t, got.body["errors"], "%v", got.body)
	node := got.body["data"].(map[string]any)["ingress"].(map[string]any)
	frontends := []any{}
	for _, f := range node["frontends"].([]any) {
		frontends = append(frontends, restShape(f.(map[string]any)))
	}
	rest := c.rest(token, id)
	wantStatus(c.t, "get over REST", rest, http.StatusOK)
	require.Equal(c.t, map[string]any{
		"id": node["entityId"], "target_entity_type": node["targetEntityType"], "target_entity_id": node["targetEntityId"], "app_name": node["appName"],
		"target_port": node["targetPort"], "frontends": frontends,
	}, rest.body)
	return node
}

// wantRefused checks that both APIs refuse the get of id as forbidden.
func (c ingressClient) wantRefused(token string, id uuid.UUID) {
	c.t.Helper()
	wantStatus(c.t, "get over REST", c.rest(token, id), http.StatusForbidden)
	require.Equal(c.t, "ingress_read_forbidden", gqlCode(c.t, c.get(token, id)))
}

func gqlCode(t *testing.T, r reply) string {
	t.Helper()
	require.NotNil(t, r.body["errors"], "%v", r.body)
	return gqlExtensions(t, r)["code"].(string)
}

func frontendIDs(node map[string]any) []string {
	out := []string{}
	for _, f := range node["frontends"].([]any) {
		out = append(out, f.(map[string]any)["fieldId"].(string))
	}
	return out
}

func TestServerServesIngresses(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	rows := ingressFrontendRows{t: t, pool: f.pool}
	c := ingressClient{t: t, base: f.base}
	ingressOf := func(frontend string) uuid.UUID {
		return rows.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, frontend)
	}
	mine, hidden, ofSession := ingressOf(f.pending), ingressOf(f.hidden), ingressOf(f.ofSession)
	other := entity.NewID[entity.ProjectKind](rows.scan(`SELECT project_id FROM deployments WHERE id = $1`, f.theirs.UUID))
	for id, project := range map[uuid.UUID]entity.ProjectID{mine: f.project, hidden: other, ofSession: f.project} {
		rows.provision(entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: id}, project)
	}
	// A second address of the ingress of pending, created after it.
	second := rows.scan(`WITH f AS (
			INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state)
			VALUES ($1, $2, 'second', 8444, 'releasing') RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT $2, 'second', id FROM f),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT $2, 8444, id FROM f)
		SELECT id FROM f`, mine, f.vpn).String()

	// The READ of the target shows nothing of the ingress or its addresses. A missing id and an
	// unreadable one get the same answer.
	const frontendOf = `query($id: UUID!) { ingressFrontend(id: $id) { ingressId } }`
	require.Equal(t, "ingress-frontend_read_bad-request", gqlCode(t, c.gql("user", frontendOf, map[string]any{"id": f.pending})))
	missing := uuid.Must(uuid.NewV7())
	c.wantRefused("user", mine)
	c.wantRefused("user", missing)
	wantStatus(t, "a missing id of a superadmin over REST", c.rest("admin", missing), http.StatusNotFound)
	require.Equal(t, "ingress_read_not-found", gqlCode(t, c.get("admin", missing)))

	// With the READ of ingresses in the project both APIs answer the ingress, releasing
	// addresses included, the newest first.
	grantIngressRead(t, rows, f.project.Runtime(), f.member)
	node := c.read("user", mine)
	require.Equal(t, mine.String(), node["entityId"])
	require.Equal(t, "deployment", node["targetEntityType"])
	require.Equal(t, f.mine.UUID.String(), node["targetEntityId"])
	require.Nil(t, node["appName"])
	require.EqualValues(t, 8000, node["targetPort"])
	require.Equal(t, []string{second, f.pending}, frontendIDs(node))
	require.Equal(t, "RELEASING", node["frontends"].([]any)[0].(map[string]any)["state"])
	require.Equal(t, "vpn", node["frontends"].([]any)[0].(map[string]any)["ingressGatewayGroupName"])
	ofApp := c.read("user", ofSession)
	require.Equal(t, "jupyter", ofApp["appName"])
	require.Nil(t, ofApp["targetPort"])

	got := c.gql("user", frontendOf, map[string]any{"id": f.pending})
	require.Equal(t, mine.String(), got.body["data"].(map[string]any)["ingressFrontend"].(map[string]any)["ingressId"])

	// The READ of the ingress alone shows its addresses, by their ids too, and its access tokens,
	// and not the target.
	c.wantRefused("user", hidden)
	unread := c.gql("user", `query($ids: [ID!]!) { nodes(ids: $ids) { id } }`,
		map[string]any{"ids": []string{compat.EncodeID(ingressTypeName, entity.NewID[ingress.Kind](hidden))}})
	require.Equal(t, []any{nil}, unread.body["data"].(map[string]any)["nodes"])
	grantIngressRead(t, rows, other.Runtime(), f.member)
	require.Equal(t, []string{f.hidden}, frontendIDs(c.read("user", hidden)))
	require.Nil(t, c.gql("user", frontendOf, map[string]any{"id": f.hidden}).body["errors"])
	require.Equal(t, "deployment_read_forbidden", gqlCode(t, c.gql("user",
		`query($id: UUID!) { deployment(id: $id) { name } }`, map[string]any{"id": f.theirs.UUID})))
	tokens := c.gql("user", `query($id: UUID!) { ingress(id: $id) { accessTokens { totalCount } } }`, map[string]any{"id": hidden})
	require.Nil(t, tokens.body["errors"], "%v", tokens.body)
	require.EqualValues(t, 0, tokens.body["data"].(map[string]any)["ingress"].(map[string]any)["accessTokens"].(map[string]any)["totalCount"])

	// nodes answers null for a missing ingress, as for the unreadable one above.
	relayID := func(id uuid.UUID) string { return compat.EncodeID(ingressTypeName, entity.NewID[ingress.Kind](id)) }
	require.Equal(t, relayID(mine), c.gql("user", `query($id: UUID!) { ingress(id: $id) { id } }`,
		map[string]any{"id": mine}).body["data"].(map[string]any)["ingress"].(map[string]any)["id"])
	nodes := c.gql("user", `query($ids: [ID!]!) { nodes(ids: $ids) { ... on Ingress { entityId targetEntityId } } }`,
		map[string]any{"ids": []string{relayID(mine), relayID(missing), relayID(hidden)}})
	require.Nil(t, nodes.body["errors"], "%v", nodes.body)
	require.Equal(t, []any{
		map[string]any{"entityId": mine.String(), "targetEntityId": f.mine.UUID.String()}, nil,
		map[string]any{"entityId": hidden.String(), "targetEntityId": f.theirs.UUID.String()},
	}, nodes.body["data"].(map[string]any)["nodes"])
	// The entityId of a node gets the same ingress.
	fromNode := nodes.body["data"].(map[string]any)["nodes"].([]any)[0].(map[string]any)["entityId"].(string)
	require.Equal(t, c.read("user", mine), c.read("user", uuid.MustParse(fromNode)))

	// An ingress whose deletion is wanted and one with no address are read like another.
	sql := func(query string, args ...any) {
		t.Helper()
		_, err := f.pool.Exec(t.Context(), query, args...)
		require.NoError(t, err)
	}
	sql(`UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, mine)
	require.Equal(t, []string{second, f.pending}, frontendIDs(c.read("user", mine)))
	sql(`DELETE FROM ingress_frontends WHERE ingress_id = $1`, ofSession)
	addressless := c.read("user", ofSession)
	require.Equal(t, ofSession.String(), addressless["entityId"])
	require.Empty(t, frontendIDs(addressless))
	// A deployment with no target port takes the first port of the revision.
	noPort := ingressOf(f.failed)
	rows.provision(entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: noPort}, f.project)
	first := c.read("user", noPort)
	require.Equal(t, noPort.String(), first["entityId"])
	require.Nil(t, first["targetPort"])
	require.Nil(t, first["appName"])

	// A deleted ingress is not found.
	sql(`DELETE FROM ingresses WHERE id = $1`, ofSession)
	wantStatus(t, "a deleted ingress over REST", c.rest("admin", ofSession), http.StatusNotFound)
	require.Equal(t, "ingress_read_not-found", gqlCode(t, c.get("admin", ofSession)))
}

// The ingress of a deployment is of its owner: a requester who creates the deployment as
// another user does not read it with a role of its own user scope.
func TestTheOwnerOfADeploymentReadsItsIngress(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	rows := ingressFrontendRows{t: t, pool: pool}
	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, pool, domain.UUID(), project.UUID())
	creator := seed.NewUser(t, pool, seed.User{Domain: domain})
	owner := seed.NewUser(t, pool, seed.User{Domain: domain})
	profile := rows.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	world := &deploymentstoretest.World{
		Pool: pool, Project: project.UUID(),
		Group:   rows.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile),
		Variant: rows.scan(`INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', '{}') RETURNING id`),
	}
	image := world.Image(t)
	// The store call of createDeployment: the requester creator acts as owner.
	request := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.1"))
	ctx := requestctx.WithActor(request, requestctx.UserActor(
		requestctx.ActorUser{ID: creator, Role: rbac.Superadmin},
		requestctx.ActorUser{ID: owner, Role: rbac.Superadmin}))
	d, err := deploymentstoretest.New(t, pool).Create(ctx, deployment.CreateInput{
		ProjectID: project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](world.Group), Name: "web",
		Revision: deployment.RevisionInput{ImageID: &image, Ports: []deployment.Port{{Port: 8000, Protocol: deployment.PortHTTP}}},
	})
	require.NoError(t, err)
	require.Equal(t, owner, d.OwnerID)
	id := rows.scan(`SELECT id FROM ingresses WHERE entity_id = $1`, d.ID.UUID())

	grantIngressRead(t, rows, owner.Runtime(), owner)
	grantIngressRead(t, rows, creator.Runtime(), creator)
	auth := namedAuth{
		"owner": {ID: owner, Role: rbac.User}, "creator": {ID: creator, Role: rbac.User},
	}
	c := ingressClient{t: t, base: startedServerAs(t, pool, auth) + app.APIPrefix}
	node := c.read("owner", id)
	require.Equal(t, id.String(), node["entityId"])
	require.Equal(t, d.ID.UUID().String(), node["targetEntityId"])
	require.Len(t, node["frontends"], 1)
	c.wantRefused("creator", id)
}
