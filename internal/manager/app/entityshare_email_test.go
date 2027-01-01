package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// offerByEmail offers the target to the address and returns the id of the share and the body
// without its id and times.
func (f *accessTokenFixture) offerByEmail(targetType, targetID, email string) (string, map[string]any) {
	f.t.Helper()
	r := as(f.t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"`+targetType+`","target_entity_id":"`+targetID+`","recipient":{"email":"`+email+`"}}`)
	wantStatus(f.t, "offer", r, http.StatusCreated)
	id := r.body["id"].(string)
	for _, key := range []string{"id", "created_at", "updated_at", "recipient_email", "target_entity_id", "target_name"} {
		delete(r.body, key)
	}
	return id, r.body
}

// answerShare sends the accept or the reject of the share over one API and returns the whole
// answer, the status and the body.
func (f *accessTokenFixture) answerShare(api, user, verb, id string) reply {
	f.t.Helper()
	if api == "rest" {
		return as(f.t, user).do(http.MethodPost, f.base+"/v2/entity-shares/"+id+"/"+verb, "")
	}
	return as(f.t, user).do(http.MethodPost, f.base+"/admin/gql",
		`{"query":"mutation($id: UUID!) { `+verb+`EntityShare(id: $id) { entityId status } }","variables":{"id":"`+id+`"}}`)
}

// userWithEmail makes a user of the name with the address and the roles a user of this test
// needs: the answer of its shares, its own reads and the folders of its personal project.
// newUser gives the ingresses of that project.
func (f *accessTokenFixture) userWithEmail(name, email string) {
	f.t.Helper()
	f.newUser(name)
	f.exec(`UPDATE users SET email = $2 WHERE id = $1`, f.users[name].UUID(), email)
	f.grantShareAnswer(name)
}

// grantShareAnswer gives the user the roles to answer its shares, to read itself and the
// folders of its personal project.
func (f *accessTokenFixture) grantShareAnswer(name string) {
	f.t.Helper()
	id := f.users[name]
	seed.NewRole(f.t, f.rows.pool, seed.Role{Scope: id.Runtime(), Users: []entity.UserID{id}, Grants: []seed.Grant{
		{On: entityshare.Type(), Perm: rbac.PermissionUpdate}, {On: entity.UserKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	personal := entity.NewID[entity.ProjectKind](f.rows.scan(`SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, id.UUID()))
	seed.NewRole(f.t, f.rows.pool, seed.Role{Scope: personal.Runtime(), Users: []entity.UserID{id},
		Grants: []seed.Grant{{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead}}})
}

func (f *accessTokenFixture) newFolder() string {
	f.t.Helper()
	id := f.rows.scan(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('shared-folder', $1, '/mnt/shared', 'user:x', 'general', false, 'rw', 'ready') RETURNING id`, f.project.UUID())
	f.rows.provision(entity.RuntimeID{Type: entity.VFolderKind{}.Type(), UUID: id}, f.project)
	return id.String()
}

// reads tells whether the user reads the folder or the ingress over both APIs.
func (f *accessTokenFixture) reads(user, kind, id string) bool {
	f.t.Helper()
	r := f.rest(user, http.MethodGet, map[string]string{"vfolder": "vfolders/", "ingress": "ingresses/"}[kind]+id, "")
	q := f.gql(user, `query($id: UUID!) { `+kind+`(id: $id) { entityId } }`, map[string]any{"id": id})
	require.Equal(f.t, r.status == http.StatusOK, q.code == "" && q.data != nil, "REST %d %q and GraphQL %q of %s", r.status, r.code, q.code, kind)
	return r.status == http.StatusOK
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerAcceptsAndRejectsSharesByEmail(t *testing.T) {
	f := newAccessTokenFixture(t)
	folder := f.newFolder()
	for _, api := range []string{"rest", "gql"} {
		name := "invitee-" + api
		f.userWithEmail(name, name+"@example.com")
		// The invited address differs from the address of the account in case.
		invited := "Invitee-" + api + "@Example.com"
		targets := map[string]string{"vfolder": folder, "ingress": f.deployment}
		for kind, target := range targets {
			id, _ := f.offerByEmail(kind, target, invited)
			require.False(t, f.reads(name, kind, target), "%s before the accept", kind)
			got := f.receivedNames(name)
			require.Contains(t, got.rest, target, "%s: received over REST", kind)
			require.Contains(t, got.gql, target, "%s: received over GraphQL", kind)
			r := f.answerShare(api, name, "accept", id)
			require.Equal(t, http.StatusOK, r.status, "%s %s: %v", api, kind, r.body)
			require.NotContains(t, r.body, "errors")
			require.True(t, f.reads(name, kind, target), "%s after the accept", kind)
		}
	}

	f.userWithEmail("rejecter", "rejecter@example.com")
	for kind, target := range map[string]string{"vfolder": folder, "ingress": f.deployment} {
		for _, api := range []string{"rest", "gql"} {
			id, _ := f.offerByEmail(kind, target, "rejecter@example.com")
			r := f.answerShare(api, "rejecter", "reject", id)
			require.Equal(t, http.StatusOK, r.status, "%s %s: %v", api, kind, r.body)
			require.NotContains(t, r.body, "errors")
			q := f.rest("rejecter", http.MethodPost, "entity-shares/my/search", `{"sides":["recipient"]}`)
			statuses := map[string]any{}
			for _, item := range q.data["items"].([]any) {
				m := item.(map[string]any)
				statuses[m["id"].(string)] = m["status"]
			}
			require.Equal(t, "rejected", statuses[id])
			require.False(t, f.reads("rejecter", kind, target), "%s after the reject", kind)
		}
	}
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerAnswersSharesByEmailOfOthersAsOnesThatDoNotExist(t *testing.T) {
	f := newAccessTokenFixture(t)
	folder := f.newFolder()
	f.userWithEmail("stranger", "stranger@example.com")
	f.userWithEmail("twin", "twin@example.com")
	f.userWithEmail("other-twin", "TWIN@example.com")
	f.userWithEmail("unverified", "unverified@example.com")
	f.exec(`UPDATE users SET email_verified = false WHERE id = $1`, f.users["unverified"].UUID())
	audited := func() (n int) {
		require.NoError(t, f.rows.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name LIKE '%_entity_share'`).Scan(&n))
		return n
	}
	cases := []struct{ user, address string }{
		{"stranger", "invited@example.com"},
		{"twin", "twin@example.com"},
		{"other-twin", "Twin@example.com"},
		{"unverified", "unverified@example.com"},
	}
	for _, c := range cases {
		id, _ := f.offerByEmail("vfolder", folder, c.address)
		before := audited()
		for _, api := range []string{"rest", "gql"} {
			for _, verb := range []string{"accept", "reject"} {
				want := f.answerShare(api, c.user, verb, uuid.Must(uuid.NewV7()).String())
				got := f.answerShare(api, c.user, verb, id)
				if api == "rest" {
					require.Equal(t, http.StatusNotFound, got.status, "%s %s %s: %v", c.user, api, verb, got.body)
				} else {
					require.Contains(t, got.body, "errors", "%s %s %s", c.user, api, verb)
				}
				require.Equal(t, want.status, got.status, "%s %s %s", c.user, api, verb)
				require.Equal(t, want.body, got.body, "%s %s %s", c.user, api, verb)
			}
		}
		require.Equal(t, before, audited(), "%s: audit records", c.user)
		require.False(t, f.reads(c.user, "vfolder", folder))
	}

	// The answer of an offer is the same whether an account has the address or not.
	_, with := f.offerByEmail("vfolder", folder, "stranger@example.com")
	_, without := f.offerByEmail("vfolder", folder, "nobody@example.com")
	require.Equal(t, with, without)

	// The share of a user of the same target is in the way of the accept and not of the reject.
	id, _ := f.offerByEmail("ingress", f.deployment, "Stranger@Example.com")
	f.share(f.deployment, "stranger")
	for _, api := range []string{"rest", "gql"} {
		r := f.answerShare(api, "stranger", "accept", id)
		if api == "rest" {
			require.Equal(t, http.StatusConflict, r.status, "%v", r.body)
			require.Equal(t, "entity-share_update_conflict", r.body["error_code"])
		} else {
			require.Contains(t, r.body, "errors")
		}
	}
	r := f.answerShare("rest", "stranger", "reject", id)
	require.Equal(t, http.StatusOK, r.status, "%v", r.body)
}

// webhookAccounts is the server of the customer: it authenticates every user name with the
// address set for it.
type webhookAccounts struct {
	mu     sync.Mutex
	emails map[string]string
}

func (w *webhookAccounts) set(username, email string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.emails[username] = email
}

func (w *webhookAccounts) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var in struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		rw.WriteHeader(http.StatusBadRequest)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(map[string]any{
		"status": "authenticated", "subject": "sub-" + in.Username,
		"profile": map[string]string{"username": in.Username, "email": w.emails[in.Username]},
	})
}

// externalLogin is a webhook login method instance of the policy create in front of accounts.
type externalLogin struct {
	f        *accessTokenFixture
	accounts *webhookAccounts
	url      string
}

func newExternalLogin(f *accessTokenFixture) externalLogin {
	f.t.Helper()
	accounts := &webhookAccounts{emails: map[string]string{}}
	server := httptest.NewServer(accounts)
	f.t.Cleanup(server.Close)
	admin := as(f.t, "admin")
	r := admin.do(http.MethodPost, f.base+"/v2/auth-providers/types/webhook/enable", "")
	wantStatus(f.t, "enable the kind", r, http.StatusOK)
	domain := f.rows.scan(`SELECT domain_id FROM users WHERE id = $1`, f.admin.UUID())
	policy := f.rows.scan(`SELECT id FROM resource_policies WHERE is_user_default`)
	r = admin.do(http.MethodPost, f.base+"/v2/auth-providers", `{"slug":"hook","kind":"webhook","name":"hook","provisioning":"create",`+
		`"create_domain_id":"`+domain.String()+`","create_resource_policy_id":"`+policy.String()+`",`+
		`"settings":{"url":"`+server.URL+`"},"secret":{"signing_secret":"test-key"}}`)
	wantStatus(f.t, "instance", r, http.StatusCreated)
	return externalLogin{f: f, accounts: accounts, url: f.base + "/v2/auth-providers/" + r.body["id"].(string)}
}

// verifiesEmails sets whether the instance takes the addresses of the server as verified.
func (e externalLogin) verifiesEmails(verified bool) {
	e.f.t.Helper()
	var server string
	require.NoError(e.f.t, e.f.rows.pool.QueryRow(e.f.t.Context(), `SELECT settings->>'url' FROM auth_providers WHERE slug = 'hook'`).Scan(&server))
	r := as(e.f.t, "admin").do(http.MethodPatch, e.url, `{"settings":{"url":"`+server+`","email_verified":`+strconv.FormatBool(verified)+`}}`)
	wantStatus(e.f.t, "settings", r, http.StatusOK)
}

// login logs the account in with the address the server gives for it.
func (e externalLogin) login(name, email string) {
	e.f.t.Helper()
	e.accounts.set(name, email)
	r := as(e.f.t, "").do(http.MethodPost, e.f.base+"/v2/auth/login", `{"slug":"hook","username":"`+name+`","password":"pw"}`)
	wantStatus(e.f.t, "login of "+name, r, http.StatusOK)
	require.Equal(e.f.t, "authenticated", r.body["status"])
}

// join is the first login of the account, and gives the user it creates the roles to answer.
func (e externalLogin) join(name, email string) {
	e.f.t.Helper()
	e.login(name, email)
	id := entity.NewID[entity.UserKind](e.f.rows.scan(`SELECT id FROM users WHERE username = $1`, name))
	e.f.users[name] = id
	e.f.auth[name] = requestctx.ActorUser{ID: id, Role: rbac.User}
	e.f.grantShareAnswer(name)
}

// refusesShare checks that the user neither accepts nor rejects the share over either API.
func (f *accessTokenFixture) refusesShare(user, id string) {
	f.t.Helper()
	for _, api := range []string{"rest", "gql"} {
		for _, verb := range []string{"accept", "reject"} {
			r := f.answerShare(api, user, verb, id)
			if api == "rest" {
				require.Equal(f.t, http.StatusNotFound, r.status, "%s %s %s: %v", user, api, verb, r.body)
			} else {
				require.Contains(f.t, r.body, "errors", "%s %s %s", user, api, verb)
			}
		}
	}
}

func (f *accessTokenFixture) accepts(user, id string) {
	f.t.Helper()
	r := f.answerShare("rest", user, "accept", id)
	require.Equal(f.t, http.StatusOK, r.status, "%s: %v", user, r.body)
}

//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerAnswersSharesByEmailOfAnExternalUserOnlyWithAVerifiedAddress(t *testing.T) {
	f := newAccessTokenFixture(t)
	folder := f.newFolder()
	external := newExternalLogin(f)

	// The IdP does not verify the address: the user logs in, again too, and does not answer a
	// share offered to it.
	external.join("unproven", "unproven@example.com")
	external.login("unproven", "unproven@example.com")
	byEmail, _ := f.offerByEmail("vfolder", folder, "Unproven@Example.com")
	f.refusesShare("unproven", byEmail)
	require.False(t, f.reads("unproven", "vfolder", folder))

	// A share that names the user does not depend on the address.
	r := as(t, "admin").do(http.MethodPost, f.base+"/v2/entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+f.deployment+`","recipient":{"user_id":"`+f.users["unproven"].String()+`"}}`)
	wantStatus(t, "share to the user", r, http.StatusCreated)
	f.accepts("unproven", r.body["id"].(string))

	// Another address that the IdP verifies says nothing about the address of the account.
	external.verifiesEmails(true)
	external.login("unproven", "elsewhere@example.com")
	f.refusesShare("unproven", byEmail)

	// The address of the account, verified, in another case.
	external.login("unproven", "UNPROVEN@example.com")
	f.accepts("unproven", byEmail)
	require.True(t, f.reads("unproven", "vfolder", folder))

	// A later login with no verification does not take it back.
	external.verifiesEmails(false)
	external.login("unproven", "unproven@example.com")
	byEmail, _ = f.offerByEmail("ingress", f.session, "unproven@example.com")
	f.accepts("unproven", byEmail)

	// A user whose first login brought a verified address.
	external.verifiesEmails(true)
	external.join("proven", "proven@example.com")
	byEmail, _ = f.offerByEmail("vfolder", folder, "proven@example.com")
	f.accepts("proven", byEmail)

	// The administrator changes the address: a change of the letter case is not one.
	external.verifiesEmails(false)
	external.join("renamed", "renamed@example.com")
	byEmail, _ = f.offerByEmail("vfolder", folder, "renamed@example.com")
	change := func(email string) {
		t.Helper()
		r := as(t, "admin").do(http.MethodPatch, f.base+"/v2/users/"+f.users["renamed"].String(), `{"email":"`+email+`"}`)
		wantStatus(t, "change the email", r, http.StatusOK)
	}
	change("Renamed@example.com")
	f.refusesShare("renamed", byEmail)
	change("new-name@example.com")
	byEmail, _ = f.offerByEmail("vfolder", folder, "new-name@example.com")
	f.accepts("renamed", byEmail)
}
