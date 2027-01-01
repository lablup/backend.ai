package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// shareIngress offers the ingress with the READ and the UPDATE and accepts the offer.
func (f *accessTokenFixture) shareIngress(ingressID, recipient string) {
	f.t.Helper()
	r := as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+ingressID+`","permissions":["read","update"],"recipient":`+recipient+`}`)
	wantStatus(f.t, "share", r, http.StatusCreated)
	r = as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares/"+r.body["id"].(string)+"/accept", "")
	wantStatus(f.t, "accept", r, http.StatusOK)
}

// received are the target names of the shares a user received, by target id, over both APIs,
// and the bodies of the two answers.
type received struct {
	rest, gql map[string]any
	bodies    string
}

func (f *accessTokenFixture) receivedNames(user string) received {
	f.t.Helper()
	names := func(a answer, id, name string) map[string]any {
		require.Empty(f.t, a.code)
		out := map[string]any{}
		for _, item := range a.data["items"].([]any) {
			m := item.(map[string]any)
			out[m[id].(string)] = m[name]
		}
		return out
	}
	r := f.rest(user, http.MethodPost, "entity-shares/my/search", `{"sides":["recipient"]}`)
	q := f.gql(user, `query { myEntityShares(sides: [RECIPIENT]) { items { targetEntityId targetName } } }`, nil)
	raw, err := json.Marshal([]any{r.data, q.data})
	require.NoError(f.t, err)
	return received{rest: names(r, "target_entity_id", "target_name"), gql: names(q, "targetEntityId", "targetName"), bodies: string(raw)}
}

func (f *accessTokenFixture) targetOf(ingressID string) (id, name string) {
	f.t.Helper()
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT i.entity_id::text, COALESCE(s.name, d.name)
		FROM ingresses i LEFT JOIN sessions s ON s.id = i.entity_id LEFT JOIN deployments d ON d.id = i.entity_id
		WHERE i.id = $1`, ingressID).Scan(&id, &name))
	return id, name
}

// targetsOfReceived are the `targetEntity` of the shares a user received, by target id.
func (f *accessTokenFixture) targetsOfReceived(user string) map[string]any {
	f.t.Helper()
	a := f.gql(user, `query { myEntityShares(sides: [RECIPIENT]) { items { targetEntityId
		targetEntity { ... on Ingress { id entityId appName targetPort frontends { url } } } } } }`, nil)
	require.Empty(f.t, a.code)
	out := map[string]any{}
	for _, item := range a.data["items"].([]any) {
		m := item.(map[string]any)
		out[m["targetEntityId"].(string)] = m["targetEntity"]
	}
	return out
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerResolvesTheIngressOfASharedIngressForWhoReadsIt(t *testing.T) {
	f := newAccessTokenFixture(t)
	f.newUser("sharee")
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: f.users["sharee"].Runtime(), Users: []entity.UserID{f.users["sharee"]},
		Grants: []seed.Grant{
			{On: entity.UserKind{}.Type(), Perm: rbac.PermissionRead},
			{On: entity.EntityShareKind{}.Type(), Perm: rbac.PermissionUpdate},
		}})
	recipient := `{"user_id":"` + f.users["sharee"].String() + `"}`
	f.shareIngress(f.deployment, recipient)
	f.shareIngress(f.session, recipient)
	// A pending share gives no READ of its ingress.
	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+f.addressless+`","permissions":["read"],"recipient":`+recipient+`}`)
	wantStatus(t, "share", r, http.StatusCreated)

	// No worker applies the frontends of the fixture, so none has an address yet.
	f.exec(`UPDATE ingress_frontends SET url = 'https://' || subdomain || '.web.example.com'`)
	got := f.targetsOfReceived("sharee")
	require.Len(t, got, 3)
	require.Nil(t, got[f.addressless], "pending")
	for id, want := range map[string]struct{ app, port any }{f.deployment: {nil, float64(8000)}, f.session: {"jupyter", nil}} {
		target, ok := got[id].(map[string]any)
		require.True(t, ok, "target of %s = %v", id, got[id])
		require.NotEmpty(t, target["id"])
		require.Equal(t, id, target["entityId"])
		require.Equal(t, want.app, target["appName"])
		require.Equal(t, want.port, target["targetPort"])
		// The addresses are read with the READ of the ingress alone.
		require.Len(t, target["frontends"], 1)
		require.Contains(t, target["frontends"].([]any)[0].(map[string]any)["url"], ".web.example.com")
	}

	// The sharee left, so it reads the share and no longer the ingress.
	left := f.rows.scan(`SELECT id FROM entity_shares WHERE target_entity_id = $1`, f.session)
	q := f.gql("sharee", `mutation($id: UUID!) { leaveEntityShare(id: $id) { entityId } }`, map[string]any{"id": left})
	require.Empty(t, q.code)
	got = f.targetsOfReceived("sharee")
	require.Contains(t, got, f.session)
	require.Nil(t, got[f.session], "left")
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerNamesTheTargetAndTheAppInSharesOfIngresses(t *testing.T) {
	f := newAccessTokenFixture(t)
	f.newUser("sharee")
	// The role of the user itself, which lists what it received.
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: f.users["sharee"].Runtime(), Users: []entity.UserID{f.users["sharee"]},
		Grants: []seed.Grant{{On: entity.UserKind{}.Type(), Perm: rbac.PermissionRead}}})

	// A share of an ingress is named after its target and its port or app, for a recipient who
	// reads neither target, and names nothing else of it.
	f.shareIngress(f.deployment, `{"user_id":"`+f.users["sharee"].String()+`"}`)
	f.shareIngress(f.session, `{"user_id":"`+f.users["sharee"].String()+`"}`)
	deployment, deploymentName := f.targetOf(f.deployment)
	session, sessionName := f.targetOf(f.session)
	want := map[string]any{f.deployment: deploymentName + ":8000", f.session: sessionName + ":jupyter"}
	got := f.receivedNames("sharee")
	require.Equal(t, want, got.rest, "REST")
	require.Equal(t, want, got.gql, "GraphQL")
	require.NotContains(t, got.bodies, deployment)
	require.NotContains(t, got.bodies, session)

	// The first port of a deployment has no app or port to name.
	f.exec(`UPDATE ingress_backends SET port = NULL WHERE ingress_id = $1`, f.deployment)
	got = f.receivedNames("sharee")
	require.Equal(t, deploymentName, got.rest[f.deployment], "REST")
	require.Equal(t, deploymentName, got.gql[f.deployment], "GraphQL")

	// The accepted ingress is read, and its deployment is not.
	r := f.rest("sharee", http.MethodGet, "ingresses/"+f.deployment, "")
	q := f.gql("sharee", `query($id: UUID!) { ingress(id: $id) { entityId } }`, map[string]any{"id": f.deployment})
	require.Equal(t, http.StatusOK, r.status, "code %q", r.code)
	require.Empty(t, q.code)
	require.Equal(t, f.deployment, q.data["entityId"])
	r = f.rest("sharee", http.MethodGet, "deployments/"+deployment, "")
	q = f.gql("sharee", `query($id: UUID!) { deployment(id: $id) { entityId } }`, map[string]any{"id": deployment})
	f.refused("deployment", refusal{http.StatusForbidden, "deployment_read_forbidden"}, r, q)

	// An ingress whose deletion is wanted takes no share.
	recipient := f.users["sharee"].String()
	r = f.rest("admin", http.MethodPost, "entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+f.deleting+`","recipient":{"user_id":"`+recipient+`"}}`)
	q = f.gql("admin", `mutation($input: CreateEntityShareInput!) { createEntityShare(input: $input) { entityId } }`,
		map[string]any{"input": map[string]any{"targetEntityType": "ingress", "targetEntityId": f.deleting, "recipient": map[string]any{"userId": recipient}}})
	f.refused("deleting", refusal{http.StatusConflict, "entity-share_create_conflict"}, r, q)

	// Shared with a project, an admin of it updates the ingress and a member does not.
	f.newUser("project-admin")
	f.newUser("project-member")
	project := entity.NewID[entity.ProjectKind](f.rows.scan(`SELECT project_id FROM deployments WHERE name = 'theirs'`))
	roles := map[string][]rbac.Permission{
		"project-admin":  {rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate, rbac.PermissionHardDelete},
		"project-member": {rbac.PermissionCreate},
	}
	for user, perms := range roles {
		grants := []seed.Grant{}
		for _, perm := range perms {
			grants = append(grants, seed.Grant{On: ingress.Kind{}.Type(), Perm: perm})
		}
		seed.NewRole(t, f.rows.pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{f.users[user]}, Grants: grants})
	}
	f.shareIngress(f.addressless, `{"project_id":"`+project.UUID().String()+`"}`)
	r, q = f.issue("project-member", f.addressless, "")
	// The member holds no READ of the ingress, so it answers as one that does not exist.
	f.refused("member", refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, r, q)
	f.issued(f.issue("project-admin", f.addressless, ""))
}
