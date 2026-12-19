package oauth2_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/oauth2"
)

const callback = "https://bai.example/api/v2/auth/redirect/o/callback"

func newMethod(t *testing.T) (authplugin.RedirectMethod, *authplugintest.FakeIdP) {
	t.Helper()
	env := authplugintest.NewEnv()
	idp := authplugintest.NewFakeIdP(t, env.Clock, "bai-o", "o-secret")
	env.HTTPClient = idp.Client()
	m, err := oauth2.NewMethod(env.Env, oauth2.Config{
		Issuer: idp.AuthorizationURL(), AuthorizationURL: idp.AuthorizationURL(), TokenURL: idp.TokenURL(), UserinfoURL: idp.UserinfoURL(),
		ClientID: "bai-o", ClientSecret: "o-secret", Scopes: []string{"profile", "email"}, AllowInsecureHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m.(authplugin.RedirectMethod), idp
}

func TestTheIdentityIsReadFromTheUserInfo(t *testing.T) {
	m, idp := newMethod(t)
	r, err := m.Begin(t.Context(), authplugin.BeginRequest{State: "s-1", CallbackURL: callback})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(r.URL)
	if u.Query().Get("state") != "s-1" || u.Query().Get("code_challenge") == "" || u.Query().Get("nonce") != "" {
		t.Errorf("authorization request = %v", u.Query())
	}
	params := idp.Authorize(t, r.URL, authplugintest.IdPUser{Sub: "42", Username: "oscar", Email: "o@example.com", EmailVerified: true})
	a, err := m.HandleCallback(t.Context(), authplugin.CallbackRequest{Method: http.MethodGet, Query: params, CallbackURL: callback, Carry: r.Carry})
	if err != nil {
		t.Fatal(err)
	}
	if a.Subject != "42" || a.Issuer != idp.AuthorizationURL() || a.Profile.Email != "o@example.com" || a.RefreshToken != "" || a.IDToken != "" {
		t.Errorf("assertion = %+v", a)
	}
	if _, err := m.HandleCallback(t.Context(), authplugin.CallbackRequest{Method: http.MethodGet, Query: params, CallbackURL: callback, Carry: r.Carry}); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("the second use of the code is %v, want invalid_credentials", err)
	}
}

func TestTheContractHolds(t *testing.T) {
	env := authplugintest.NewEnv()
	idp := authplugintest.NewFakeIdP(t, env.Clock, "bai-o", "o-secret")
	env.HTTPClient = idp.Client()
	m, err := oauth2.NewMethod(env.Env, oauth2.Config{
		Issuer: "provider", AuthorizationURL: idp.AuthorizationURL(), TokenURL: idp.TokenURL(), UserinfoURL: idp.UserinfoURL(), ClientID: "bai-o", ClientSecret: "o-secret", AllowInsecureHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rm := m.(authplugin.RedirectMethod)
	if err := rm.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := rm.Begin(t.Context(), authplugin.BeginRequest{State: "s", CallbackURL: callback})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	for code, want := range map[string]classify.Class{
		"access_denied": classify.ClassRejected, "temporarily_unavailable": classify.ClassUnavailable, "invalid_request": classify.ClassInvalidCredentials,
	} {
		_, err := rm.HandleCallback(t.Context(), authplugin.CallbackRequest{Method: http.MethodGet, Query: url.Values{"error": {code}}, Carry: r.Carry})
		if got := classify.Classify(err); got != want {
			t.Errorf("error %s is %s, want %s", code, got, want)
		}
	}
}

func TestACheckWithAWrongSecretIsUnavailable(t *testing.T) {
	env := authplugintest.NewEnv()
	idp := authplugintest.NewFakeIdP(t, env.Clock, "bai-o", "o-secret")
	env.HTTPClient = idp.Client()
	m, err := oauth2.NewMethod(env.Env, oauth2.Config{
		Issuer: "provider", AuthorizationURL: idp.AuthorizationURL(), TokenURL: idp.TokenURL(), UserinfoURL: idp.UserinfoURL(), ClientID: "bai-o", ClientSecret: "wrong", AllowInsecureHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Check(t.Context()); classify.Classify(err) != classify.ClassUnavailable {
		t.Errorf("Check with a wrong secret is %v, want unavailable", err)
	}
}

func TestTheConfigurationIsChecked(t *testing.T) {
	env := authplugintest.NewEnv()
	if _, err := oauth2.NewMethod(env.Env, oauth2.Config{Issuer: "p", ClientID: "c", AuthorizationURL: "not an address", TokenURL: "https://t.example", UserinfoURL: "https://u.example"}); err == nil {
		t.Error("a bad address was accepted")
	}
}

func TestAnHTTPAddressIsRejectedUnlessAllowed(t *testing.T) {
	env := authplugintest.NewEnv()
	cfg := oauth2.Config{Issuer: "p", ClientID: "c", AuthorizationURL: "http://a.example/authorize", TokenURL: "https://t.example", UserinfoURL: "https://u.example"}
	if _, err := oauth2.NewMethod(env.Env, cfg); err == nil {
		t.Error("an http authorization address was accepted")
	}
	cfg.AllowInsecureHTTP = true
	if _, err := oauth2.NewMethod(env.Env, cfg); err != nil {
		t.Errorf("an http address with the explicit setting: %v", err)
	}
}
