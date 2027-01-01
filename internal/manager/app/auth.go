package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/api/middleware"
	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/ldap"
	"github.com/lablup/backend.ai/internal/authplugin/oauth2"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
	"github.com/lablup/backend.ai/internal/authplugin/webhook"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	ldapclientservice "github.com/lablup/backend.ai/internal/service/ldapclient"
	loginservice "github.com/lablup/backend.ai/internal/service/login"
	loginstore "github.com/lablup/backend.ai/internal/store/api/login"
	loginfailurestore "github.com/lablup/backend.ai/internal/store/api/loginfailure"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// authSlot is the slot of the login routes (REST tag auth). The tag is REST only. The credential
// login, the redirect login, its steps, the logout and the TOTP enrollment of the acting user run
// on flow. The TOTP routes are not open paths: they take the session or the token.
type authSlot struct {
	emptySlot
	flow  *loginservice.Flow
	store *loginstore.Store
	// options are the login options of the flow and of the session authenticator.
	options login.Options
}

func (s *authSlot) build(d storeDeps) error {
	carry, err := secretcol.NewRowBound(d.secrets, schema.LoginChallengesCarry)
	if err != nil {
		return err
	}
	totpKey, err := secretcol.New(d.secrets, schema.UsersTotpKey)
	if err != nil {
		return err
	}
	providerSecret, err := secretcol.New(d.secrets, schema.AuthProvidersSecret)
	if err != nil {
		return err
	}
	idToken, err := secretcol.NewRowBound(d.secrets, schema.LoginSessionsIDToken)
	if err != nil {
		return err
	}
	store, err := loginstore.New(loginstore.Deps{
		Pipeline: d.env,
		Carry:    carry, TOTPKey: totpKey, ProviderSecret: providerSecret, IDToken: idToken,
	})
	if err != nil {
		return err
	}
	s.store = store
	failures, err := loginfailurestore.New(loginfailurestore.Deps{Pipeline: d.env})
	if err != nil {
		return err
	}
	kinds, err := authProviderRegistry(d.registries)
	if err != nil {
		return err
	}
	for _, p := range []authplugin.Provider{
		&passwordProvider{users: store, bcrypt: userstore.Bcrypt{}}, ldap.Provider{Directory: ldapclientservice.New()}, webhook.Provider{}, oidc.Provider{}, oauth2.Provider{},
	} {
		if err := authplugin.Register(kinds, p); err != nil {
			return err
		}
	}
	identities, err := slotOf[*userIdentitySlot](d)
	if err != nil {
		return err
	}
	env := newAuthPluginEnv()
	s.options = login.DefaultOptions()
	s.flow, err = loginservice.New(loginservice.Deps{
		Store: store, Failures: failureCounter{store: failures}, Methods: loginMethods{registry: kinds, env: env, cache: newMethodCache()}, Rand: env.Rand, Now: env.Clock.Now,
		Hasher: userstore.PBKDF2Hasher{}, Bcrypt: userstore.Bcrypt{}, Identities: identityResolver{store: identities.store}, Options: s.options,
		Redirect: login.RedirectOptions{CallbackBase: callbackBase(d.publicURL), ReturnOrigins: d.webOrigins, DefaultReturn: d.webDefault},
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

// actAsUsers returns the login store as the users a request may act as.
func (st stores) actAsUsers() (middleware.ActAsUsers, error) {
	for _, sl := range st.slots {
		if s, ok := sl.(*authSlot); ok && s.store != nil {
			return s.store, nil
		}
	}
	return nil, errors.New("the login store is not built")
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

func (c failureCounter) BlockedOwn(ctx context.Context, key loginfailure.Key) (bool, error) {
	err := c.store.CheckOwn(ctx, key)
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

// authenticator returns the authenticator of the requests: the user token of the Authorization
// header, or the session cookie when the request has no such header.
func (st stores) authenticator(now func() time.Time, lastUsedInterval time.Duration) (middleware.Authenticator, error) {
	bearer, err := st.bearerAuthenticator(now, lastUsedInterval)
	if err != nil {
		return nil, err
	}
	for _, sl := range st.slots {
		if s, ok := sl.(*authSlot); ok && s.store != nil {
			session := middleware.NewSessionAuthenticator(s.store, authrest.SessionCookieName, now, s.options.SessionIdleLimit)
			return middleware.EitherAuthenticator{Bearer: bearer, Session: session}, nil
		}
	}
	return nil, errors.New("the login store is not built")
}
