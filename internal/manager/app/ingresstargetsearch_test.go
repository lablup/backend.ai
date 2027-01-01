package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ingressTarget is the session or the deployment of an ingress: kind is `session` or
// `deployment`.
type ingressTarget struct {
	kind string
	id   string
}

func (f *accessTokenFixture) searchedTarget(ingressID string) ingressTarget {
	f.t.Helper()
	var kind string
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT entity_type FROM ingresses WHERE id = $1`, ingressID).Scan(&kind))
	return ingressTarget{kind: kind, id: f.rows.scan(`SELECT entity_id FROM ingresses WHERE id = $1`, ingressID).String()}
}

// searchTargetIngresses searches the ingresses of a target over both APIs, REST first. body is
// the REST body; variables are the GraphQL ones.
func (f *accessTokenFixture) searchTargetIngresses(user string, target ingressTarget, body string, variables map[string]any) [2]answer {
	f.t.Helper()
	rest := f.rest(user, http.MethodPost, target.kind+"s/"+target.id+"/ingresses/search", body)
	query := `query($id: UUID!, $filter: IngressFilter, $orderBy: [IngressOrderBy!], $limit: Int, $offset: Int) {
		` + target.kind + `(id: $id) { ingresses(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) { totalCount items { ` + ingressSearchFields + ` } } } }`
	if variables == nil {
		variables = map[string]any{}
	}
	variables["id"] = target.id
	gql := f.gql(user, query, variables)
	if gql.data != nil {
		gql.data, _ = gql.data["ingresses"].(map[string]any)
	}
	return [2]answer{rest, gql}
}

// shareTarget shares the target with the user, with the READ, and accepts the share.
func (f *accessTokenFixture) shareTarget(target ingressTarget, user string) {
	f.t.Helper()
	r := as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"`+target.kind+`","target_entity_id":"`+target.id+`","permissions":["read"],"recipient":{"user_id":"`+f.users[user].String()+`"}}`)
	wantStatus(f.t, "share", r, http.StatusCreated)
	wantStatus(f.t, "accept", as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares/"+r.body["id"].(string)+"/accept", ""), http.StatusOK)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerSearchesIngressesOfATarget(t *testing.T) {
	f := newAccessTokenFixture(t)
	// A second address of f.deployment, in a public group: one ingress with two addresses.
	public := as(t, "admin").do(http.MethodPost, f.base+"/v2/ingress-gateway-groups",
		`{"name":"open","purpose":"public","network":"external","wildcard_domain":"open.example.com"}`)
	wantStatus(t, "public group", public, http.StatusCreated)
	f.exec(`WITH x AS (INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state)
		VALUES ($1, $2, 'two', 443, 'applied') RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT $2, 'two', id FROM x)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT $2, 443, id FROM x`,
		f.deployment, public.body["id"])

	deployment, session := f.searchedTarget(f.deployment), f.searchedTarget(f.session)
	read := func(types ...entity.Type) []seed.Grant {
		out := []seed.Grant{}
		for _, typ := range types {
			out = append(out, seed.Grant{On: typ, Perm: rbac.PermissionRead})
		}
		return out
	}
	// both reads the targets and the ingresses of the project; targeter the targets only, and
	// reader the ingresses only.
	f.newUser("both")
	f.grant("both", read(entity.DeploymentKind{}.Type(), entity.SessionKind{}.Type(), ingress.Kind{}.Type())...)
	// personalRole is a role in the personal project of the user, where a share to the user
	// lands and which caps it.
	personalRole := func(user string, types ...entity.Type) {
		personal := entity.NewID[entity.ProjectKind](f.rows.scan(`SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, f.users[user].UUID()))
		seed.NewRole(t, f.rows.pool, seed.Role{Scope: personal.Runtime(), Users: []entity.UserID{f.users[user]}, Grants: read(types...)})
	}
	// owner is shared the deployment and owns one of its ingresses.
	f.newUser("owner")
	personalRole("owner", entity.DeploymentKind{}.Type())
	// The role of the user itself reads the ingress it owns.
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: f.users["owner"].Runtime(), Users: []entity.UserID{f.users["owner"]}, Grants: read(ingress.Kind{}.Type())})
	f.shareTarget(deployment, "owner")
	owned := f.ownedBy("owner")
	// sharee is shared the targets only.
	f.newUser("sharee")
	personalRole("sharee", entity.DeploymentKind{}.Type(), entity.SessionKind{}.Type(), ingress.Kind{}.Type())
	f.shareTarget(deployment, "sharee")
	f.shareTarget(session, "sharee")
	// ingressSharee is shared the ingresses only.
	f.newUser("ingressSharee")
	f.share(f.deployment, "ingressSharee")
	f.share(f.session, "ingressSharee")

	ofDeployment := []string{f.deployment, owned}
	for _, user := range []string{"admin", "monitor", "both"} {
		f.foundIngresses(user+" of the deployment", f.searchTargetIngresses(user, deployment, `{}`, nil), ofDeployment...)
		f.foundIngresses(user+" of the session", f.searchTargetIngresses(user, session, `{}`, nil), f.session)
	}
	f.foundIngresses("owner", f.searchTargetIngresses("owner", deployment, `{}`, nil), owned)
	for _, user := range []string{"targeter", "sharee"} {
		f.foundIngresses(user+" of the deployment", f.searchTargetIngresses(user, deployment, `{}`, nil))
		f.foundIngresses(user+" of the session", f.searchTargetIngresses(user, session, `{}`, nil))
	}
	// Without the READ of the target the search is forbidden, even with its ingress shared.
	for _, user := range []string{"reader", "ingressSharee", "outsider"} {
		f.forbidden(user+" of the deployment", f.searchTargetIngresses(user, deployment, `{}`, nil))
		f.forbidden(user+" of the session", f.searchTargetIngresses(user, session, `{}`, nil))
	}
	for _, kind := range []string{"deployment", "session"} {
		path := kind + "s/" + uuid.Must(uuid.NewV7()).String() + "/ingresses/search"
		require.Equal(t, http.StatusForbidden, f.rest("both", http.MethodPost, path, `{}`).status, "missing %s", kind)
		for _, user := range []string{"admin", "monitor"} {
			require.Empty(t, entityIDs(t, f.rest(user, http.MethodPost, path, `{}`)), "missing %s: %s", kind, user)
		}
	}

	// One ingress holds both addresses.
	one := f.searchTargetIngresses("both", deployment, `{"filter":{"target_port":{"equals":8000}}}`,
		map[string]any{"filter": map[string]any{"targetPort": map[string]any{"equals": 8000}}})
	f.foundIngresses("two addresses", one, f.deployment)
	require.Len(t, one[0].data["items"].([]any)[0].(map[string]any)["frontends"].([]any), 2)
	require.Len(t, one[1].data["items"].([]any)[0].(map[string]any)["frontends"].([]any), 2)

	page := f.searchTargetIngresses("both", deployment, `{"order_by":[{"created_at":"asc"}],"limit":1,"offset":1}`,
		map[string]any{"orderBy": []any{map[string]any{"createdAt": "ASC"}}, "limit": 1, "offset": 1})
	require.Equal(t, []string{owned}, entityIDs(t, page[0]))
	require.Equal(t, []string{owned}, entityIDs(t, page[1]))
}
