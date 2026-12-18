package app

import (
	"context"
	crand "crypto/rand"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/api/middleware"
	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	loginservice "github.com/lablup/backend.ai/internal/service/login"
	loginstore "github.com/lablup/backend.ai/internal/store/api/login"
	loginfailurestore "github.com/lablup/backend.ai/internal/store/api/loginfailure"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
)

// authSlot is the slot of the login routes (REST tag auth). The tag is REST only. The credential
// login, its steps and the logout run on flow; the redirect operations answer 501.
type authSlot struct {
	emptySlot
	flow  *loginservice.Flow
	store *loginstore.Store
}

func (s *authSlot) build(d storeDeps) error {
	store, err := loginstore.New(loginstore.Deps{Pools: d.pools, Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	failures, err := loginfailurestore.New(loginfailurestore.Deps{Pools: d.pools})
	if err != nil {
		return err
	}
	if d.authKinds == nil {
		return errors.New("the login method kind registry is not set")
	}
	if err := authplugin.Register(d.authKinds, loginservice.NewPasswordProvider(store)); err != nil {
		return err
	}
	identities, err := slotOf[*userIdentitySlot](d)
	if err != nil {
		return err
	}
	s.flow, err = loginservice.New(loginservice.Deps{
		Store: store, Failures: failureCounter{store: failures}, Registry: d.authKinds, Env: d.authEnv,
		Hasher: userstore.PBKDF2Hasher{}, Identities: identities.store, Options: login.DefaultOptions(),
	})
	return err
}

func (s *authSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	authrest.Mount(mux, baseURL, s.flow, v)
}

// openPaths lists the login routes: the caller has no session yet. The logout reads the session
// cookie itself. The callback and the back-channel logout are called by the IdP and are verified
// by the plugin of the instance.
func (*authSlot) openPaths() []string {
	return []string{
		"POST " + apiPrefix + "/v2/auth/discover",
		"POST " + apiPrefix + "/v2/auth/login",
		"POST " + apiPrefix + "/v2/auth/login-options",
		"POST " + apiPrefix + "/v2/auth/login/continue",
		"POST " + apiPrefix + "/v2/auth/login/state",
		"POST " + apiPrefix + "/v2/auth/logout",
		"POST " + apiPrefix + "/v2/auth/redirect/{slug}/start",
		"GET " + apiPrefix + "/v2/auth/redirect/{slug}/callback",
		"POST " + apiPrefix + "/v2/auth/redirect/{slug}/callback",
		"POST " + apiPrefix + "/v2/auth/redirect/{slug}/backchannel-logout",
	}
}

// failureCounter adapts the store of the failed logins to loginservice.Failures: the store reports
// a blocked key as loginfailure.ErrBlocked.
type failureCounter struct {
	store *loginfailurestore.Store
}

func (c failureCounter) Blocked(ctx context.Context, key loginfailure.Key) (bool, error) {
	err := c.store.Check(ctx, key)
	if errors.Is(err, loginfailure.ErrBlocked) {
		return true, nil
	}
	return false, err
}

func (c failureCounter) Record(ctx context.Context, key loginfailure.Key) error {
	return c.store.RecordFailure(ctx, key)
}

func (c failureCounter) Clear(ctx context.Context, key loginfailure.Key) error {
	return c.store.Clear(ctx, key)
}

// newAuthEnv is what a login method plugin reaches outside itself.
func newAuthEnv() authplugin.Env {
	return authplugin.Env{
		HTTPClient: &http.Client{Timeout: authHTTPTimeout},
		Dialer:     authDialer{},
		Rand:       crand.Reader,
		Clock:      wallClock{},
		Logger:     slog.Default(),
	}
}

// authHTTPTimeout bounds a call of a login method plugin to the IdP.
const authHTTPTimeout = 10 * time.Second

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

type authDialer struct{}

func (authDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (authDialer) DialTLSContext(ctx context.Context, network, address string, cfg *tls.Config) (net.Conn, error) {
	d := tls.Dialer{Config: cfg}
	return d.DialContext(ctx, network, address)
}

// authenticator returns the authenticator of the requests: the user token of the Authorization
// header, or the session cookie when the request has no such header.
func (st stores) authenticator(now func() time.Time, lastUsedInterval, sessionIdleLimit time.Duration) (middleware.Authenticator, error) {
	bearer, err := st.bearerAuthenticator(now, lastUsedInterval)
	if err != nil {
		return nil, err
	}
	for _, sl := range st.slots {
		if s, ok := sl.(*authSlot); ok && s.store != nil {
			session := middleware.NewSessionAuthenticator(s.store, authrest.SessionCookieName, now, sessionIdleLimit)
			return middleware.EitherAuthenticator{Bearer: bearer, Session: session}, nil
		}
	}
	return nil, errors.New("the login store is not built")
}
