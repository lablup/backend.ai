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

// A request that acts as another user changes no password, whoever the target is. An input with
// a password is rejected as a whole, and the rest of a bulk update is applied.
func TestActAsRejectsAPasswordChange(t *testing.T) {
	pool := migrationtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	domain := f.Domain()
	admin, other, third := f.User(domain), f.User(domain), f.User(domain)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE users SET email_verified = true, password = 'old-' || id::text WHERE id = ANY($1)`,
		[]uuid.UUID{admin.UUID(), other.UUID(), third.UUID()})
	exec(`UPDATE users SET role = 'superadmin' WHERE id = ANY($1)`, []uuid.UUID{admin.UUID(), other.UUID()})
	cookie := func(user entity.UserID) string {
		t.Helper()
		secret, err := login.NewSecret(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '30 days')`, user.UUID(), secret.Hash)
		return secret.Value
	}
	adminCookie := cookie(admin)
	cookie(other)
	cookie(third)
	base := startedEncryptingServer(t, pool)

	send := func(actAs, method, path, body string) sessionReply {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: authrest.SessionCookieName, Value: adminCookie})
		if actAs != "" {
			req.Header.Set(middleware.ActAsHeader, actAs)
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
	gql := func(actAs, query string) sessionReply {
		t.Helper()
		body, err := json.Marshal(map[string]string{"query": query})
		if err != nil {
			t.Fatal(err)
		}
		return send(actAs, http.MethodPost, "/admin/gql", string(body))
	}
	type item struct {
		id                    entity.UserID
		password, description string
	}
	restInput := func(i item) string {
		t.Helper()
		in := map[string]string{}
		if i.password != "" {
			in["password"] = i.password
		}
		if i.description != "" {
			in["description"] = i.description
		}
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	gqlInput := func(i item) string {
		var fields []string
		if i.password != "" {
			fields = append(fields, `password: "`+i.password+`"`)
		}
		if i.description != "" {
			fields = append(fields, `description: "`+i.description+`"`)
		}
		return "{" + strings.Join(fields, ", ") + "}"
	}
	restUpdate := func(actAs string, i item) sessionReply {
		t.Helper()
		return send(actAs, http.MethodPatch, "/v2/users/"+i.id.String(), restInput(i))
	}
	gqlUpdate := func(actAs string, i item) sessionReply {
		t.Helper()
		return gql(actAs, `mutation { updateUser(id: "`+i.id.String()+`", input: `+gqlInput(i)+`) { id } }`)
	}
	restBulk := func(actAs string, items ...item) sessionReply {
		t.Helper()
		var list []string
		for _, i := range items {
			list = append(list, `{"id":"`+i.id.String()+`","input":`+restInput(i)+`}`)
		}
		return send(actAs, http.MethodPost, "/v2/users/partial-bulk-update", `{"items":[`+strings.Join(list, ",")+`]}`)
	}
	gqlBulk := func(actAs string, items ...item) sessionReply {
		t.Helper()
		var list []string
		for _, i := range items {
			list = append(list, `{id: "`+i.id.String()+`", input: `+gqlInput(i)+`}`)
		}
		return gql(actAs, `mutation { partialBulkUpdateUser(input: {items: [`+strings.Join(list, ", ")+`]}) { successes { id: entityId } failed { id } } }`)
	}
	// bulkIDs returns the ids of successes and of failed, each sorted.
	bulkIDs := func(r sessionReply) (successes, failed []string) {
		t.Helper()
		type ref struct {
			ID string `json:"id"`
		}
		type payload struct {
			Successes []ref `json:"successes"`
			Failed    []ref `json:"failed"`
		}
		var out struct {
			payload
			Data struct {
				PartialBulkUpdateUser payload `json:"partialBulkUpdateUser"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			t.Fatal(err)
		}
		for _, s := range append(out.Successes, out.Data.PartialBulkUpdateUser.Successes...) {
			successes = append(successes, s.ID)
		}
		for _, s := range append(out.Failed, out.Data.PartialBulkUpdateUser.Failed...) {
			failed = append(failed, s.ID)
		}
		slices.Sort(successes)
		slices.Sort(failed)
		return successes, failed
	}
	ids := func(users ...entity.UserID) []string {
		var out []string
		for _, u := range users {
			out = append(out, u.String())
		}
		slices.Sort(out)
		return out
	}
	column := func(sql string, user entity.UserID) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(t.Context(), sql, user.UUID()).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	password := func(user entity.UserID) string {
		t.Helper()
		return column(`SELECT password FROM users WHERE id = $1`, user)
	}
	description := func(user entity.UserID) string {
		t.Helper()
		return column(`SELECT COALESCE(description, '') FROM users WHERE id = $1`, user)
	}
	// kept is what a refused password change leaves as it was.
	kept := func(user entity.UserID) string {
		t.Helper()
		return password(user) + "|" + description(user) + "|" + column(`SELECT COALESCE(string_agg(id::text || ':' || status::text, ',' ORDER BY id), '')
			FROM login_sessions WHERE user_id = $1`, user)
	}
	targets := []entity.UserID{admin, other, third}
	before := map[entity.UserID]string{}
	for _, u := range targets {
		before[u] = kept(u)
	}

	actAs := other.String()
	for _, target := range targets {
		in := item{id: target, password: "new-password-1", description: "refused"}
		if got := restUpdate(actAs, in); got.status != http.StatusForbidden {
			t.Errorf("REST update of %s acting = %+v", target, got)
		}
		if got := gqlUpdate(actAs, in); !strings.Contains(got.body, "forbidden") {
			t.Errorf("GraphQL update of %s acting = %+v", target, got)
		}
		if got := kept(target); got != before[target] {
			t.Errorf("%s after a refused update = %q, want %q", target, got, before[target])
		}
	}

	// The items with no password of a bulk update are applied.
	for name, bulk := range map[string]func(string, ...item) sessionReply{"REST": restBulk, "GraphQL": gqlBulk} {
		for _, c := range []struct {
			refused []entity.UserID
			applied entity.UserID
		}{
			{[]entity.UserID{admin, third}, other},
			{[]entity.UserID{other}, third},
		} {
			items := []item{{id: c.applied, description: "bulk by " + name}}
			for _, u := range c.refused {
				items = append(items, item{id: u, password: "new-password-2", description: "refused"})
				before[u] = kept(u)
			}
			got := bulk(actAs, items...)
			successes, failed := bulkIDs(got)
			if got.status != http.StatusOK || !slices.Equal(successes, ids(c.applied)) || !slices.Equal(failed, ids(c.refused...)) {
				t.Errorf("%s bulk update acting = %+v, want %v applied and %v failed", name, got, c.applied, c.refused)
			}
			if d := description(c.applied); d != "bulk by "+name {
				t.Errorf("description after the %s bulk update = %q", name, d)
			}
			for _, u := range c.refused {
				if k := kept(u); k != before[u] {
					t.Errorf("%s after a refused %s bulk update = %q, want %q", u, name, k, before[u])
				}
			}
		}
	}

	// A field other than the password is updated with the header.
	for name, update := range map[string]func(string, item) sessionReply{"REST": restUpdate, "GraphQL": gqlUpdate} {
		got := update(actAs, item{id: third, description: "by " + name})
		if got.status != http.StatusOK || strings.Contains(got.body, `"errors"`) || description(third) != "by "+name {
			t.Errorf("%s update of a description acting = %+v", name, got)
		}
	}

	// With no header the superadmin changes the same passwords. Its own is the last: the change
	// ends its login session.
	for _, c := range []struct {
		name   string
		update func(string, item) sessionReply
		target entity.UserID
	}{{"REST", restUpdate, third}, {"GraphQL", gqlUpdate, other}} {
		old := password(c.target)
		got := c.update("", item{id: c.target, password: "new-password-3"})
		if got.status != http.StatusOK || strings.Contains(got.body, `"errors"`) || password(c.target) == old {
			t.Errorf("%s update with no header = %+v", c.name, got)
		}
	}
	for name, bulk := range map[string]func(string, ...item) sessionReply{"REST": restBulk, "GraphQL": gqlBulk} {
		old := password(third)
		got := bulk("", item{id: third, password: "new-password-4 " + name})
		successes, failed := bulkIDs(got)
		if got.status != http.StatusOK || !slices.Equal(successes, ids(third)) || len(failed) != 0 || password(third) == old {
			t.Errorf("%s bulk update with no header = %+v", name, got)
		}
	}
	old := password(admin)
	if got := restUpdate("", item{id: admin, password: "new-password-5"}); got.status != http.StatusOK || password(admin) == old {
		t.Errorf("own password with no header = %+v", got)
	}
}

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
