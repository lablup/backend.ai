package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

// methodOf runs Authenticate over a and returns the method of the actor the handler sees.
func methodOf(t *testing.T, a middleware.Authenticator, r *http.Request) requestctx.AuthMethod {
	t.Helper()
	var got requestctx.Actor
	rec := httptest.NewRecorder()
	middleware.Authenticate(a)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = requestctx.ActorFrom(r.Context())
	})).ServeHTTP(rec, r)
	if rec.Code != http.StatusOK || got.Kind != requestctx.ActorKindUser {
		t.Fatalf("status = %d, actor = %+v", rec.Code, got)
	}
	return got.Method
}

func TestAuthenticateNamesTheMethodOfEachAuthenticator(t *testing.T) {
	sessions := &fakeSessions{}
	cookie := sessions.addSession(t, nil)
	session := middleware.NewSessionAuthenticator(sessions, sessionCookie, sessionNow, idleLimit)
	cookieRequest := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		return r
	}
	personal := tokenFixture(t)
	cli := tokenFixture(t)
	parsed, err := usertoken.Parse(cli.text)
	if err != nil {
		t.Fatal(err)
	}
	cli.tokens.cred.Kind = usertoken.KindCLI
	cli.text = usertoken.Compose(usertoken.KindCLI, parsed.ID, parsed.Secret)
	tokenRequest := func(f fixture) (middleware.Authenticator, *http.Request) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+f.text)
		bearer := middleware.NewBearerAuthenticator(f.tokens, func() time.Time { return f.now }, time.Minute)
		return middleware.EitherAuthenticator{Bearer: bearer, Session: session}, r
	}

	if got := methodOf(t, session, cookieRequest()); got != requestctx.AuthMethodLoginSession {
		t.Errorf("session = %q", got)
	}
	if got := methodOf(t, middleware.EitherAuthenticator{Bearer: rejecting{}, Session: session}, cookieRequest()); got != requestctx.AuthMethodLoginSession {
		t.Errorf("either, cookie = %q", got)
	}
	a, r := tokenRequest(personal)
	if got := methodOf(t, a, r); got != requestctx.AuthMethodPersonalToken {
		t.Errorf("personal token = %q", got)
	}
	a, r = tokenRequest(cli)
	if got := methodOf(t, a, r); got != requestctx.AuthMethodCLIToken {
		t.Errorf("CLI token = %q", got)
	}
}

// An authenticator that names no method leaves it unknown, also inside EitherAuthenticator.
func TestAnAuthenticatorThatNamesNoMethodLeavesItUnknown(t *testing.T) {
	plain := authFunc(func(*http.Request) (requestctx.ActorUser, error) { return requestctx.ActorUser{}, nil })
	for name, a := range map[string]middleware.Authenticator{
		"plain":  plain,
		"either": middleware.EitherAuthenticator{Bearer: plain, Session: plain},
	} {
		if got := methodOf(t, a, httptest.NewRequest(http.MethodGet, "/", nil)); got != requestctx.AuthMethodUnknown {
			t.Errorf("%s = %q", name, got)
		}
	}
}
