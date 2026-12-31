package migrationtest_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// apiPrefix is the path the API of manager/app lives under.
const apiPrefix = "/api"

// unreachableURL is a valid URL no server answers: the pool opens lazily, so it needs no database.
const unreachableURL = "postgres://u:p@127.0.0.1:1/db"

// bearerAuth authenticates a request that carries a bearer token: "admin" is a superadmin,
// "user" a user with no permission, anything else is refused.
type bearerAuth struct{ admin, user entity.UserID }

func (a bearerAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	switch r.Header.Get("Authorization") {
	case "Bearer admin":
		return requestctx.ActorUser{ID: a.admin, Role: rbac.Superadmin}, nil
	case "Bearer user":
		return requestctx.ActorUser{ID: a.user, Role: rbac.User}, nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

// startedServerAs runs the production assembly on the database of pool with the authenticator of
// the test and a standby that no server answers, as the tests of manager/app do. It returns the
// base URL of the server.
func startedServerAs(t *testing.T, pool *pgxpool.Pool, auth middleware.Authenticator) string {
	t.Helper()
	o := app.Options{Authenticator: auth}
	o.ListenAddr = "127.0.0.1:0"
	o.Postgres = db.Options{
		URL:                    dbtest.URL(t, pool),
		StandbyURL:             unreachableURL,
		StandbyApplicationName: "standby-1",
		StandbyProbeInterval:   time.Second,
	}
	c, err := o.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(t.Context()) })
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String()
}

type reply struct {
	status int
	body   map[string]any
}

// client sends the requests of a test with a bearer token.
type client struct {
	t     *testing.T
	token string
}

func as(t *testing.T, token string) client { return client{t: t, token: token} }

func (c client) do(method, url, body string) reply {
	t, token := c.t, c.token
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := reply{status: resp.StatusCode}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("body %q is not JSON: %v", raw, err)
		}
	}
	return out
}

func wantStatus(t *testing.T, step string, r reply, status int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("%s: status = %d, want %d, body %v", step, r.status, status, r.body)
	}
}
