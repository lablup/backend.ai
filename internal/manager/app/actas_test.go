package app_test

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/middleware"
	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
)

// A superadmin's login session with the act-as header runs as the user of the header over REST
// and GraphQL, and the audit log names both.
func TestActAsOverRESTAndGraphQL(t *testing.T) {
	pool := migrationtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	domain := f.Domain()
	project := f.Project(domain)
	group := f.Group("actas")
	admin, alice, blocked := f.User(domain), f.User(domain), f.User(domain)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE users SET email_verified = true WHERE id = ANY($1)`, []uuid.UUID{admin.UUID(), alice.UUID()})
	exec(`UPDATE users SET role = 'superadmin' WHERE id = $1`, admin.UUID())
	f.Session(sessionstoretest.SessionSpec{Project: project, User: admin, Group: group, Name: "of-admin"})
	f.Session(sessionstoretest.SessionSpec{Project: project, User: alice, Group: group, Name: "of-alice"})
	f.Grant(alice, alice.Runtime(), session.Type(), rbac.PermissionRead)
	// Fixture.Session puts a session in its project only, and the list reads each session.
	f.Grant(alice, project.Runtime(), session.Type(), rbac.PermissionRead)
	// A permission row holds one bit.
	f.Grant(alice, alice.Runtime(), entity.UserKind{}.Type(), rbac.PermissionRead)
	f.Grant(alice, alice.Runtime(), entity.UserKind{}.Type(), rbac.PermissionUpdate)
	f.Grant(alice, project.Runtime(), vfolder.Type(), rbac.PermissionCreate)
	exec(`UPDATE storage_policies SET permissions = '{create-vfolder}' WHERE id = (SELECT storage_policy_id FROM users WHERE id = $1)`, alice.UUID())
	var volume uuid.UUID
	if err := pool.QueryRow(t.Context(), `WITH g AS (INSERT INTO storage_groups (name) VALUES ('g-actas') RETURNING id)
		INSERT INTO storage_volumes (name, storage_group_id) SELECT 'v-actas', id FROM g RETURNING id`).Scan(&volume); err != nil {
		t.Fatal(err)
	}
	cookie := func(user entity.UserID) string {
		t.Helper()
		secret, err := login.NewSecret(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '30 days')`, user.UUID(), secret.Hash)
		return secret.Value
	}
	adminCookie, aliceCookie := cookie(admin), cookie(alice)
	var adminEmail string
	if err := pool.QueryRow(t.Context(), `SELECT email FROM users WHERE id = $1`, admin.UUID()).Scan(&adminEmail); err != nil {
		t.Fatal(err)
	}
	adminToken := issueToken(t, pool, "--user", adminEmail, "--name", "a")
	base := startedEncryptingServer(t, pool)

	type caller struct {
		cookie, token, actAs string
	}
	send := func(c caller, path, body string) sessionReply {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if c.cookie != "" {
			req.AddCookie(&http.Cookie{Name: authrest.SessionCookieName, Value: c.cookie})
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		if c.actAs != "" {
			req.Header.Set(middleware.ActAsHeader, c.actAs)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return sessionReply{status: res.StatusCode, body: string(raw), header: res.Header}
	}
	gql := func(query string) string {
		body, err := json.Marshal(map[string]string{"query": query})
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	names := func(body string) []string {
		t.Helper()
		type page struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		var out struct {
			page
			Data struct {
				MySessions page `json:"mySessions"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range append(out.Items, out.Data.MySessions.Items...) {
			got = append(got, item.Name)
		}
		return got
	}

	itself := caller{cookie: adminCookie}
	acting := caller{cookie: adminCookie, actAs: alice.String()}
	mySessions := gql(`{ mySessions { items { name } } }`)
	for _, c := range []struct {
		who  caller
		want []string
	}{{itself, []string{"of-admin"}}, {acting, []string{"of-alice"}}} {
		for path, body := range map[string]string{"/v2/sessions/my/search": `{}`, "/admin/gql": mySessions} {
			got := send(c.who, path, body)
			if got.status != http.StatusOK || !slices.Equal(names(got.body), c.want) {
				t.Errorf("%s as %q = %+v, want %v", path, c.who.actAs, got, c.want)
			}
		}
	}

	// A read of the superadmin alone is refused to the user it acts as.
	adminSessions := gql(`{ adminSessions { totalCount } }`)
	if got := send(itself, "/v2/sessions/search", `{}`); got.status != http.StatusOK {
		t.Errorf("admin search = %+v", got)
	}
	if got := send(acting, "/v2/sessions/search", `{}`); got.status != http.StatusForbidden {
		t.Errorf("admin search acting = %+v", got)
	}
	if got := send(itself, "/admin/gql", adminSessions); got.status != http.StatusOK || strings.Contains(got.body, `"errors"`) {
		t.Errorf("adminSessions = %+v", got)
	}
	if got := send(acting, "/admin/gql", adminSessions); !strings.Contains(got.body, "forbidden") {
		t.Errorf("adminSessions acting = %+v", got)
	}

	// The header is refused the same way on both APIs, and the operation does not run.
	for _, c := range []struct {
		name   string
		who    caller
		status int
	}{
		{"a user", caller{cookie: aliceCookie, actAs: admin.String()}, http.StatusForbidden},
		{"a token of a superadmin", caller{token: adminToken, actAs: alice.String()}, http.StatusForbidden},
		{"no such user", caller{cookie: adminCookie, actAs: uuid.Must(uuid.NewV7()).String()}, http.StatusNotFound},
		{"a user that may not log in", caller{cookie: adminCookie, actAs: blocked.String()}, http.StatusForbidden},
		{"not a UUID", caller{cookie: adminCookie, actAs: "alice"}, http.StatusBadRequest},
	} {
		for path, body := range map[string]string{"/v2/sessions/my/search": `{}`, "/admin/gql": mySessions} {
			if got := send(c.who, path, body); got.status != c.status || strings.Contains(got.body, "of-") {
				t.Errorf("%s on %s = %+v, want %d", c.name, path, got, c.status)
			}
		}
	}

	// The login sessions and the TOTP key of a user are not reached on its behalf.
	if got := send(caller{cookie: aliceCookie}, "/v2/login-sessions/my/search", `{}`); got.status != http.StatusOK {
		t.Errorf("own login sessions = %+v", got)
	}
	if got := send(acting, "/v2/login-sessions/my/search", `{}`); got.status != http.StatusForbidden {
		t.Errorf("login sessions acting = %+v", got)
	}
	myLoginSessions := gql(`{ myLoginSessions { totalCount } }`)
	if got := send(caller{cookie: aliceCookie}, "/admin/gql", myLoginSessions); got.status != http.StatusOK || strings.Contains(got.body, `"errors"`) {
		t.Errorf("own myLoginSessions = %+v", got)
	}
	if got := send(acting, "/admin/gql", myLoginSessions); !strings.Contains(got.body, "forbidden") {
		t.Errorf("myLoginSessions acting = %+v", got)
	}
	// The user has no password, so its own enrollment asks for none.
	if got := send(caller{cookie: aliceCookie}, "/v2/auth/totp/enroll", `{}`); got.status != http.StatusOK {
		t.Errorf("own TOTP enrollment = %+v", got)
	}
	if got := send(acting, "/v2/auth/totp/enroll", `{}`); got.status != http.StatusForbidden {
		t.Errorf("TOTP enrollment acting = %+v", got)
	}

	created := send(acting, "/v2/vfolders", `{"name":"by-actas","project_id":"`+project.String()+`","storage_volume_id":"`+volume.String()+`"}`)
	if created.status != http.StatusCreated {
		t.Fatalf("create a vfolder acting = %+v", created)
	}
	var requester, actedAs string
	if err := pool.QueryRow(t.Context(), `SELECT triggered_by::text, acted_as::text FROM audit_logs WHERE action_name = 'create_vfolder'`).Scan(&requester, &actedAs); err != nil {
		t.Fatal(err)
	}
	if requester != admin.UUID().String() || actedAs != alice.UUID().String() {
		t.Errorf("audit record = %s as %s, want %s as %s", requester, actedAs, admin, alice)
	}
}
