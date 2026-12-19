package oidc_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
)

const callback = "https://bai.example/api/v2/auth/redirect/a/callback"

func alice() authplugintest.IdPUser {
	return authplugintest.IdPUser{Sub: "sub-alice", Username: "alice", Email: "alice@example.com", EmailVerified: true, Name: "Alice"}
}

type fixture struct {
	idp    *authplugintest.FakeIdP
	env    authplugintest.Env
	method authplugin.Method
}

func newFixture(t *testing.T, mod func(*oidc.Config)) fixture {
	t.Helper()
	env := authplugintest.NewEnv()
	idp := authplugintest.NewFakeIdP(t, env.Clock, "bai-a", "a-secret")
	env.HTTPClient = idp.Client()
	cfg := oidc.Config{Issuer: idp.Issuer, ClientID: "bai-a", ClientSecret: "a-secret", Scopes: oidc.DefaultScopes(), AllowInsecureHTTP: true}
	if mod != nil {
		mod(&cfg)
	}
	m, err := oidc.NewMethod(env.Env, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{idp: idp, env: env, method: m}
}

func (f fixture) begin(t *testing.T) authplugin.Redirect {
	t.Helper()
	r, err := f.method.(authplugin.RedirectMethod).Begin(t.Context(), authplugin.BeginRequest{State: "state-1", CallbackURL: callback})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f fixture) callback(t *testing.T, r authplugin.Redirect, method string) authplugin.CallbackRequest {
	t.Helper()
	params := f.idp.Authorize(t, r.URL, alice())
	req := authplugin.CallbackRequest{Method: method, CallbackURL: callback, Carry: r.Carry}
	if method == http.MethodPost {
		req.Form = params
	} else {
		req.Query = params
	}
	return req
}

func TestTheRedirectCarriesTheStateTheNonceAndTheChallenge(t *testing.T) {
	f := newFixture(t, nil)
	r := f.begin(t)
	u, err := url.Parse(r.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for _, k := range []string{"state", "nonce", "code_challenge"} {
		if q.Get(k) == "" {
			t.Errorf("the authorization request has no %s", k)
		}
	}
	if q.Get("state") != "state-1" || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != callback || q.Get("scope") != "openid profile email" {
		t.Errorf("authorization request = %v", q)
	}
	var carry map[string]string
	if err := json.Unmarshal(r.Carry, &carry); err != nil || carry["nonce"] != q.Get("nonce") || carry["verifier"] == "" {
		t.Errorf("carry = %s, err %v: want the nonce of the request and a verifier", r.Carry, err)
	}
	if strings.Contains(r.URL, carry["verifier"]) {
		t.Error("the authorization request carries the code verifier")
	}
}

func TestTheCallbackIsVerifiedByGetAndByPost(t *testing.T) {
	f := newFixture(t, nil)
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		a, err := f.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), f.callback(t, f.begin(t), m))
		if err != nil {
			t.Fatalf("%s callback: %v", m, err)
		}
		if a.Issuer != f.idp.Issuer || a.Subject != "sub-alice" || a.Profile.Email != "alice@example.com" || !a.Profile.EmailVerified || a.Profile.Username != "alice" {
			t.Errorf("%s assertion = %+v", m, a)
		}
		if a.ExternalSessionRef != "sid-sub-alice" || a.IDToken == "" || a.RefreshToken == "" {
			t.Errorf("%s assertion has sid %q, id token %v, refresh token %v", m, a.ExternalSessionRef, a.IDToken != "", a.RefreshToken != "")
		}
		if err := a.Validate(); err != nil {
			t.Error(err)
		}
	}
}

func TestACallbackThatDoesNotVerifyIsRefused(t *testing.T) {
	cases := map[string]func(*fixture, *authplugin.CallbackRequest){
		"a wrong nonce": func(f *fixture, _ *authplugin.CallbackRequest) { f.idp.Nonce = "another-nonce" },
		"an expired ID token": func(f *fixture, _ *authplugin.CallbackRequest) {
			f.idp.ExpiredIDToken = true
		},
		"no iat": func(f *fixture, _ *authplugin.CallbackRequest) { f.idp.OmitIAT = true },
		"a nbf in the future": func(f *fixture, _ *authplugin.CallbackRequest) {
			f.idp.NotBefore = f.env.Clock.Now().Add(time.Hour)
		},
		"a code of another login": func(_ *fixture, r *authplugin.CallbackRequest) { r.Query.Set("code", "code-unknown") },
		"no code":                 func(_ *fixture, r *authplugin.CallbackRequest) { r.Query.Del("code") },
		"another issuer":          func(_ *fixture, r *authplugin.CallbackRequest) { r.Query.Set("iss", "https://evil.example") },
		"a carry of another login": func(_ *fixture, r *authplugin.CallbackRequest) {
			r.Carry = []byte(`{"nonce":"x","verifier":"` + strings.Repeat("v", 43) + `"}`)
		},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			req := f.callback(t, f.begin(t), http.MethodGet)
			mod(&f, &req)
			_, err := f.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), req)
			if class := classify.Classify(err); class != classify.ClassInvalidCredentials {
				t.Errorf("%s is %s (%v), want invalid_credentials", name, class, err)
			}
		})
	}
}

func TestAnIDTokenSignedByAnotherKeyIsRefused(t *testing.T) {
	f := newFixture(t, nil)
	other := newFixture(t, nil)
	req := f.callback(t, f.begin(t), http.MethodGet)
	// The IdP of f answers the token request but signs with the key of another IdP.
	f.idp.IDTokenSigner = other.idp
	_, err := f.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), req)
	if class := classify.Classify(err); class != classify.ClassInvalidCredentials {
		t.Errorf("a token of another key is %s (%v), want invalid_credentials", class, err)
	}
}

func TestAnErrorTheIdPReportsIsRejectedOrUnavailable(t *testing.T) {
	f := newFixture(t, nil)
	rm := f.method.(authplugin.RedirectMethod)
	for code, want := range map[string]classify.Class{
		"access_denied": classify.ClassRejected, "server_error": classify.ClassUnavailable, "invalid_scope": classify.ClassInvalidCredentials,
	} {
		_, err := rm.HandleCallback(t.Context(), authplugin.CallbackRequest{Method: http.MethodGet, Query: url.Values{"error": {code}}, Carry: f.begin(t).Carry})
		if got := classify.Classify(err); got != want {
			t.Errorf("error %s is %s (%v), want %s", code, got, err, want)
		}
	}
}

func TestTheAuthorizationCodeIsUsedOnce(t *testing.T) {
	f := newFixture(t, nil)
	req := f.callback(t, f.begin(t), http.MethodGet)
	rm := f.method.(authplugin.RedirectMethod)
	if _, err := rm.HandleCallback(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.HandleCallback(t.Context(), req); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("the second use of the code is %v, want invalid_credentials", err)
	}
}

func TestRefreshKeepsRevokesAndIsUndecided(t *testing.T) {
	f := newFixture(t, nil)
	a, err := f.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), f.callback(t, f.begin(t), http.MethodGet))
	if err != nil {
		t.Fatal(err)
	}
	r := f.method.(authplugin.Refresher)
	got, err := r.Refresh(t.Context(), authplugin.Session{Issuer: a.Issuer, Subject: a.Subject, RefreshToken: a.RefreshToken})
	if err != nil || got.RefreshToken == "" || got.IDToken == "" {
		t.Fatalf("Refresh = %+v, %v", got, err)
	}
	if _, err := r.Refresh(t.Context(), authplugin.Session{Issuer: a.Issuer, Subject: a.Subject}); classify.Classify(err) != classify.ClassUndecided {
		t.Errorf("a refresh with no token is %v, want undecided", err)
	}
	f.idp.Revoke(a.Subject)
	if _, err := r.Refresh(t.Context(), authplugin.Session{Issuer: a.Issuer, Subject: a.Subject, RefreshToken: got.RefreshToken}); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("a refresh of a blocked account is %v, want revoked", err)
	}
}

func TestTheLogoutAddressHasTheHintAndTheReturn(t *testing.T) {
	f := newFixture(t, nil)
	got, err := f.method.(authplugin.Logouter).LogoutURL(t.Context(), authplugin.LogoutRequest{
		Session: authplugin.Session{IDToken: "the-id-token"}, PostLogoutURL: "https://bai.example/",
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(got)
	if err != nil || u.Query().Get("id_token_hint") != "the-id-token" || u.Query().Get("post_logout_redirect_uri") != "https://bai.example/" || !strings.HasSuffix(u.Path, "/logout") {
		t.Errorf("logout address = %q (%v)", got, err)
	}
}

func TestTheBackchannelLogoutTokenIsVerified(t *testing.T) {
	f := newFixture(t, nil)
	b := f.method.(authplugin.BackchannelLogouter)
	got, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "sid-1", "jti-1")}}})
	if err != nil || got.Subject != "sub-alice" || got.ExternalSessionRef != "sid-1" || got.Issuer != f.idp.Issuer {
		t.Fatalf("VerifyBackchannelLogout = %+v, %v", got, err)
	}
	bad := map[string]string{
		"a replay":               f.idp.LogoutToken("sub-alice", "sid-1", "jti-1"),
		"no subject and no sid":  f.idp.LogoutToken("", "", "jti-2"),
		"no token":               "",
		"an ID token":            "a.b.c",
		"a token of another key": newFixture(t, nil).idp.LogoutToken("sub-alice", "sid-1", "jti-3"),
	}
	for name, token := range bad {
		_, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {token}}})
		if class := classify.Classify(err); class != classify.ClassInvalidCredentials {
			t.Errorf("%s is %s (%v), want invalid_credentials", name, class, err)
		}
	}
	f.env.Clock.Set(f.env.Clock.Now().Add(time.Hour))
	if _, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "", "jti-4")}}}); err != nil {
		t.Errorf("a fresh token an hour later: %v", err)
	}
}

func TestTheInstancesOfTheSameKindAreIndependent(t *testing.T) {
	a, b := newFixture(t, nil), newFixture(t, nil)
	ra, err := a.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), a.callback(t, a.begin(t), http.MethodGet))
	if err != nil {
		t.Fatal(err)
	}
	rb, err := b.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), b.callback(t, b.begin(t), http.MethodGet))
	if err != nil {
		t.Fatal(err)
	}
	if ra.Issuer == rb.Issuer {
		t.Errorf("two IdPs gave the same issuer %q", ra.Issuer)
	}
	// A code of one IdP is no code of the other.
	req := a.callback(t, a.begin(t), http.MethodGet)
	if _, err := b.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), req); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("a code of the other IdP is %v, want invalid_credentials", err)
	}
}

func TestCheckReadsTheDiscoveryAndTheKeys(t *testing.T) {
	f := newFixture(t, nil)
	if err := f.method.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	func() { defer f.idp.Server.Close() }()
	if err := newFixtureAt(t, f.idp.Issuer).Check(t.Context()); classify.Classify(err) != classify.ClassUnavailable {
		t.Errorf("Check of a stopped IdP is %v, want unavailable", err)
	}
}

func newFixtureAt(t *testing.T, issuer string) authplugin.Method {
	t.Helper()
	env := authplugintest.NewEnv()
	env.HTTPClient = &http.Client{Timeout: time.Second}
	m, err := oidc.NewMethod(env.Env, oidc.Config{Issuer: issuer, ClientID: "bai-a", Scopes: oidc.DefaultScopes(), AllowInsecureHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTheConfigurationIsChecked(t *testing.T) {
	env := authplugintest.NewEnv()
	for name, cfg := range map[string]oidc.Config{
		"no issuer":           {ClientID: "c", Scopes: oidc.DefaultScopes()},
		"no openid scope":     {Issuer: "https://idp.example", ClientID: "c", Scopes: []string{"email"}},
		"an http issuer":      {Issuer: "http://idp.example", ClientID: "c", Scopes: oidc.DefaultScopes()},
		"a bad response mode": {Issuer: "https://idp.example", ClientID: "c", Scopes: oidc.DefaultScopes(), ResponseMode: "fragment"},
	} {
		if _, err := oidc.NewMethod(env.Env, cfg); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := oidc.NewMethod(authplugin.Env{}, oidc.Config{Issuer: "https://idp.example", ClientID: "c", Scopes: oidc.DefaultScopes()}); err == nil {
		t.Error("an empty Env was accepted")
	}
}

func TestThePluginLogsNoToken(t *testing.T) {
	f := newFixture(t, nil)
	a, err := f.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), f.callback(t, f.begin(t), http.MethodGet))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{a.IDToken, a.RefreshToken, "a-secret"} {
		if strings.Contains(f.env.Log.Text(), secret) {
			t.Errorf("the plugin logged a secret")
		}
	}
}

func TestTheKeysAndTheDiscoveryAreFetchedOnceForManyRequests(t *testing.T) {
	f := newFixture(t, nil)
	b := f.method.(authplugin.BackchannelLogouter)
	for i := range 3 {
		jti := "jti-" + string(rune('a'+i))
		if _, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "", jti)}}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.idp.Hits("/jwks"); n != 1 {
		t.Errorf("the JWKS was fetched %d times, want 1", n)
	}
	if n := f.idp.Hits("/.well-known/openid-configuration"); n != 1 {
		t.Errorf("the discovery document was fetched %d times, want 1", n)
	}
}

func TestALogoutTokenSentTwiceIsRefusedTheSecondTime(t *testing.T) {
	f := newFixture(t, nil)
	b := f.method.(authplugin.BackchannelLogouter)
	req := authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "sid-1", "jti-once")}}}
	if _, err := b.VerifyBackchannelLogout(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := b.VerifyBackchannelLogout(t.Context(), req); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("the second send is %v, want invalid_credentials", err)
	}
}

func TestAForgottenLogoutTokenVerifiesAgain(t *testing.T) {
	f := newFixture(t, nil)
	b := f.method.(authplugin.BackchannelLogouter)
	req := authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "sid-1", "jti-forget")}}}
	got, err := b.VerifyBackchannelLogout(t.Context(), req)
	if err != nil || got.Forget == nil {
		t.Fatalf("verify = %+v, %v, want a Forget", got, err)
	}
	got.Forget()
	if _, err := b.VerifyBackchannelLogout(t.Context(), req); err != nil {
		t.Errorf("the token after Forget is %v, want verified", err)
	}
	if _, err := b.VerifyBackchannelLogout(t.Context(), req); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("the token sent again is %v, want invalid_credentials", err)
	}
}

func TestTheLastKeysVerifyWhileTheIdPKeysAreDown(t *testing.T) {
	f := newFixture(t, nil)
	b := f.method.(authplugin.BackchannelLogouter)
	if _, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "", "jti-1")}}}); err != nil {
		t.Fatal(err)
	}
	f.idp.SetKeysDown(true)
	f.env.Clock.Set(f.env.Clock.Now().Add(time.Hour))
	if _, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "", "jti-2")}}}); err != nil {
		t.Errorf("a token verified with the last keys: %v", err)
	}
	f.env.Clock.Set(f.env.Clock.Now().Add(48 * time.Hour))
	if _, err := b.VerifyBackchannelLogout(t.Context(), authplugin.BackchannelRequest{Form: url.Values{"logout_token": {f.idp.LogoutToken("sub-alice", "", "jti-3")}}}); classify.Classify(err) != classify.ClassUnavailable {
		t.Errorf("with keys older than a day and none fetched: %v, want unavailable", err)
	}
}

func TestARefreshWhoseIDTokenDoesNotVerifyIsInvalidCredentials(t *testing.T) {
	f := newFixture(t, nil)
	r := f.begin(t)
	a, err := f.method.(authplugin.RedirectMethod).HandleCallback(t.Context(), f.callback(t, r, http.MethodGet))
	if err != nil {
		t.Fatal(err)
	}
	f.idp.IDTokenSigner = newFixture(t, nil).idp
	_, err = f.method.(authplugin.Refresher).Refresh(t.Context(), authplugin.Session{Subject: a.Subject, RefreshToken: a.RefreshToken})
	if classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("Refresh = %v, want invalid_credentials", err)
	}
}
