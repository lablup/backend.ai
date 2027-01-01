package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

const createMyTokenMutation = `mutation($id: UUID!, $input: CreateIngressAccessTokenInput!) { createMyIngressAccessToken(ingressId: $id, input: $input) { token accessToken { ` + accessTokenFields + ` } } }`

// issueMy creates a token of the caller over both APIs. An empty expiry leaves it out.
func (f *accessTokenFixture) issueMy(user, ingressID, expires string) (answer, answer) {
	f.t.Helper()
	body, input := `{}`, map[string]any{}
	if expires != "" {
		body, input = `{"expires_at":"`+expires+`"}`, map[string]any{"expiresAt": expires}
	}
	return f.rest(user, http.MethodPost, "ingresses/"+ingressID+"/access-tokens/my", body),
		f.gql(user, createMyTokenMutation, map[string]any{"id": ingressID, "input": input})
}

// issued checks that both issues succeeded and returns their tokens in the names of REST.
func (f *accessTokenFixture) issued(rest, gql answer) []map[string]any {
	f.t.Helper()
	require.Equal(f.t, http.StatusCreated, rest.status, "code %q", rest.code)
	require.Empty(f.t, gql.code)
	return []map[string]any{rest.data["access_token"].(map[string]any), restToken(gql.data["accessToken"].(map[string]any))}
}

// newUser creates a user with its personal project, which a share to the user needs, and gives
// it the READ and the UPDATE of the ingresses of that project.
func (f *accessTokenFixture) newUser(name string) {
	f.t.Helper()
	domain := f.rows.scan(`SELECT domain_id FROM users WHERE id = $1`, f.admin.UUID())
	r := as(f.t, "admin").do(http.MethodPost, f.base+"/v2/users",
		`{"domain_id":"`+domain.String()+`","email":"`+name+`@example.com","username":"`+name+`","password":"Password-of-`+name+`-1!"}`)
	wantStatus(f.t, "user", r, http.StatusCreated)
	f.users[name] = entity.NewID[entity.UserKind](uuid.MustParse(r.body["id"].(string)))
	f.auth[name] = requestctx.ActorUser{ID: f.users[name], Role: rbac.User}
	personal := entity.NewID[entity.ProjectKind](f.rows.scan(`SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, f.users[name].UUID()))
	seed.NewRole(f.t, f.rows.pool, seed.Role{Scope: personal.Runtime(), Users: []entity.UserID{f.users[name]}, Grants: []seed.Grant{
		{On: ingress.Kind{}.Type(), Perm: rbac.PermissionRead}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionUpdate},
		{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead},
	}})
}

// share shares the ingress with the user, with the READ and the UPDATE, and accepts the share.
func (f *accessTokenFixture) share(ingressID, user string) {
	f.t.Helper()
	r := as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+ingressID+`","permissions":["read","update"],"recipient":{"user_id":"`+f.users[user].String()+`"}}`)
	wantStatus(f.t, "share", r, http.StatusCreated)
	r = as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares/"+r.body["id"].(string)+"/accept", "")
	wantStatus(f.t, "accept", r, http.StatusOK)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerIssuesPersonalIngressAccessTokens(t *testing.T) {
	f := newAccessTokenFixture(t)
	day := 24 * time.Hour
	at := func(d time.Duration) string {
		return time.Now().Add(d).UTC().Truncate(time.Second).Format(time.RFC3339)
	}

	// A user the ingress is shared with issues a token that records that user, and the reads of
	// the ingress answer it. A superadmin records itself too, and an ingress with no address
	// takes the token.
	f.newUser("sharee")
	rest, gql := f.issueMy("sharee", f.deployment, "")
	f.refused("before the share", refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, rest, gql)
	f.share(f.deployment, "sharee")
	for _, c := range []struct{ user, ingress string }{
		{"sharee", f.deployment}, {"editor", f.session}, {"admin", f.addressless},
	} {
		for _, made := range f.issued(f.issueMy(c.user, c.ingress, "")) {
			require.Equal(t, f.users[c.user].String(), made["user_id"], c.user)
			require.Equal(t, c.ingress, made["ingress_id"], c.user)
			expires, err := time.Parse(time.RFC3339, made["expires_at"].(string))
			require.NoError(t, err)
			require.WithinDuration(t, time.Now().Add(90*day), expires, time.Hour)
			rest, gql := f.get("reader", made["id"].(string))
			require.Equal(t, made, rest.data, c.user)
			require.Equal(t, made, restToken(gql.data), c.user)
		}
		rest, gql := f.search("reader", c.ingress, nil, nil)
		require.Len(t, ids(t, rest), 2)
		require.Equal(t, ids(t, rest), ids(t, gql))
		for _, item := range rest.data["items"].([]any) {
			require.Equal(t, f.users[c.user].String(), item.(map[string]any)["user_id"], c.user)
		}
		for _, item := range gql.data["items"].([]any) {
			require.Equal(t, f.users[c.user].String(), item.(map[string]any)["userId"], c.user)
		}
	}

	// The token of the other issue records no user.
	for _, made := range f.issued(f.issue("editor", f.deployment, "")) {
		require.Nil(t, made["user_id"])
	}

	// The input names no user: GraphQL refuses one, and REST does not read it.
	other := f.users["admin"].String()
	gql = f.gql("editor", createMyTokenMutation, map[string]any{"id": f.deployment, "input": map[string]any{"userId": other}})
	require.NotEmpty(t, gql.code)
	require.Nil(t, gql.data)
	rest = f.rest("editor", http.MethodPost, "ingresses/"+f.deployment+"/access-tokens/my?user_id="+other, `{"user_id":"`+other+`"}`)
	require.Equal(t, http.StatusCreated, rest.status, "code %q", rest.code)
	require.Equal(t, f.users["editor"].String(), rest.data["access_token"].(map[string]any)["user_id"])

	// The expiry is that of the other issue.
	named := at(10 * day)
	for _, made := range f.issued(f.issueMy("editor", f.deployment, named)) {
		expires, err := time.Parse(time.RFC3339, made["expires_at"].(string))
		require.NoError(t, err)
		require.Equal(t, named, expires.UTC().Format(time.RFC3339))
	}
	for _, expires := range []string{at(-time.Hour), at(366 * day)} {
		rest, gql := f.issueMy("editor", f.deployment, expires)
		f.refused(expires, refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, rest, gql)
	}

	before := f.dump("ingress_access_tokens")
	// With the READ of the ingress only the issue is forbidden.
	for _, user := range []string{"reader", "monitor"} {
		rest, gql := f.issueMy(user, f.deployment, "")
		f.refused(user, refusal{http.StatusForbidden, "ingress-access-token_create_forbidden"}, rest, gql)
	}
	// Without it the ingress answers as one that does not exist, whatever the permission on the
	// target.
	missing := uuid.Must(uuid.NewV7()).String()
	for user, of := range map[string]string{"targeter": f.deployment, "editor": f.hidden} {
		rest, gql := f.issueMy(user, of, "")
		f.refused(user, refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, rest, gql)
		noRest, noGQL := f.issueMy(user, missing, "")
		f.refused(user+" missing", refusal{http.StatusBadRequest, "ingress-access-token_create_bad-request"}, noRest, noGQL)
		require.Equal(t, rest.data["msg"], noRest.data["msg"], user)
	}
	rest, gql = f.issueMy("admin", missing, "")
	f.refused("missing ingress", refusal{http.StatusNotFound, "ingress-access-token_create_not-found"}, rest, gql)
	for name, of := range map[string]string{"deleting": f.deleting, "ending deployment": f.endingDeployment, "ending session": f.endingSession} {
		for _, user := range []string{"editor", "admin"} {
			rest, gql := f.issueMy(user, of, "")
			f.refused(name, refusal{http.StatusConflict, "ingress-access-token_create_conflict"}, rest, gql)
		}
	}
	require.Equal(t, before, f.dump("ingress_access_tokens"), "a refused issue made a token")

	// The audit records name the user and the ingress.
	var count int
	require.NoError(t, f.rows.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs
		WHERE action_name = 'create_my_ingress_access_token' AND status = 'success'
			AND triggered_by = $1 AND acted_as = $2 AND entity_id = $3`,
		f.users["sharee"].String(), f.users["sharee"].UUID(), f.deployment).Scan(&count))
	require.Equal(t, 2, count)

	f.noSecrets()
}
