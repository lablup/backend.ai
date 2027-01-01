package app

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/oauth2"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

const contractCallback = "https://bai.example/api/v2/auth/redirect/test/callback"

// contractCallbacks makes the callback requests of RunRedirect: the browser of the user signs in
// at the IdP and returns what Begin asked for.
func contractCallbacks(t *testing.T, idp *authplugintest.FakeIdP, user authplugintest.IdPUser) func(string) func(authplugin.Redirect) authplugin.CallbackRequest {
	t.Helper()
	return func(method string) func(authplugin.Redirect) authplugin.CallbackRequest {
		return func(r authplugin.Redirect) authplugin.CallbackRequest {
			params := idp.Authorize(t, r.URL, user)
			req := authplugin.CallbackRequest{Method: method, Carry: r.Carry, CallbackURL: contractCallback}
			if method == http.MethodPost {
				req.Form = params
			} else {
				req.Query = params
			}
			return req
		}
	}
}

func errorCallback(code string) func(authplugin.Redirect) authplugin.CallbackRequest {
	return func(r authplugin.Redirect) authplugin.CallbackRequest {
		return authplugin.CallbackRequest{Method: http.MethodGet, Carry: r.Carry, CallbackURL: contractCallback, Query: url.Values{"error": {code}}}
	}
}

// contractIdP is an instance of a kind with the IdP it logs in to.
type contractIdP struct {
	env authplugin.Env
	idp *authplugintest.FakeIdP
	in  authplugintest.Instance
}

// loggedIn is the assertion of a user who logged in at the IdP, made with a method of its own.
func (c contractIdP) loggedIn(t *testing.T, user authplugintest.IdPUser) authplugin.Assertion {
	t.Helper()
	settings, err := entityext.NewSettings(c.in.Settings)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.in.Provider.Configure(c.env, authplugin.Config{Slug: "other", Settings: settings, Secret: c.in.Secret})
	if err != nil {
		t.Fatal(err)
	}
	rm := m.(authplugin.RedirectMethod)
	begin, err := rm.Begin(t.Context(), authplugin.BeginRequest{State: "state-pre-login", CallbackURL: contractCallback})
	if err != nil {
		t.Fatal(err)
	}
	a, err := rm.HandleCallback(t.Context(), contractCallbacks(t, c.idp, user)(http.MethodGet)(begin))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTheOIDCPluginPassesTheContract(t *testing.T) {
	t.Parallel()
	env := authplugintest.NewEnv()
	idp := authplugintest.NewFakeIdP(t, env.Clock, "bai", "client-secret")
	env.HTTPClient = idp.Client()
	in := authplugintest.Instance{
		Provider: oidc.Provider{}, Env: &env,
		Settings: []byte(`{"issuer":"` + idp.Issuer + `","client_id":"bai","allow_insecure_http":true}`),
		Secret:   []byte(`{"client_secret":"client-secret"}`),
	}
	alice := authplugintest.IdPUser{Sub: "sub-alice", Username: "alice", Email: "alice@example.com", EmailVerified: true, Name: "Alice"}
	gone := authplugintest.IdPUser{Sub: "sub-gone", Username: "gone", Email: "gone@example.com", EmailVerified: true}
	callbacks := contractCallbacks(t, idp, alice)
	known := contractIdP{env: env.Env, idp: idp, in: in}
	live := known.loggedIn(t, alice)
	revoked := known.loggedIn(t, gone)
	idp.Revoke(gone.Sub)

	authplugintest.RunRedirect(t, authplugintest.RedirectCase{
		Instance:    in,
		CallbackURL: contractCallback,
		Valid:       []func(authplugin.Redirect) authplugin.CallbackRequest{callbacks(http.MethodGet), callbacks(http.MethodPost)},
		Bad: func(r authplugin.Redirect) authplugin.CallbackRequest {
			req := callbacks(http.MethodGet)(r)
			req.Query.Set("code", "code-unknown")
			return req
		},
		Rejected: errorCallback("access_denied"),
		Optional: &authplugintest.OptionalCase{
			Alive:             authplugin.Session{Issuer: live.Issuer, Subject: live.Subject, ExternalSessionRef: live.ExternalSessionRef, IDToken: live.IDToken, RefreshToken: live.RefreshToken},
			Revoked:           authplugin.Session{Issuer: revoked.Issuer, Subject: revoked.Subject, RefreshToken: revoked.RefreshToken},
			Backchannel:       url.Values{"logout_token": {idp.LogoutToken(alice.Sub, "sid-1", "jti-contract")}},
			BackchannelEnds:   authplugin.BackchannelLogout{Issuer: idp.Issuer, Subject: alice.Sub, ExternalSessionRef: "sid-1"},
			BadBackchannel:    url.Values{"logout_token": {"a.b.c"}},
			PostLogoutURL:     "https://bai.example/",
			WantLogoutContain: "id_token_hint=",
		},
	})
}

func TestTheOAuth2PluginPassesTheContract(t *testing.T) {
	t.Parallel()
	env := authplugintest.NewEnv()
	idp := authplugintest.NewFakeIdP(t, env.Clock, "bai-o", "o-secret")
	env.HTTPClient = idp.Client()
	in := authplugintest.Instance{
		Provider: oauth2.Provider{}, Env: &env,
		Settings: []byte(`{"issuer":"provider","authorization_url":"` + idp.AuthorizationURL() + `","token_url":"` + idp.TokenURL() + `","userinfo_url":"` + idp.UserinfoURL() + `","client_id":"bai-o","allow_insecure_http":true}`),
		Secret:   []byte(`{"client_secret":"o-secret"}`),
	}
	callbacks := contractCallbacks(t, idp, authplugintest.IdPUser{Sub: "42", Username: "oscar", Email: "o@example.com", EmailVerified: true})
	authplugintest.RunRedirect(t, authplugintest.RedirectCase{
		Instance:    in,
		CallbackURL: contractCallback,
		Valid:       []func(authplugin.Redirect) authplugin.CallbackRequest{callbacks(http.MethodGet), callbacks(http.MethodPost)},
		Bad: func(r authplugin.Redirect) authplugin.CallbackRequest {
			req := callbacks(http.MethodGet)(r)
			req.Query.Set("code", "code-unknown")
			return req
		},
		Rejected: errorCallback("access_denied"),
	})
}
