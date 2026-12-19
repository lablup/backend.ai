package loginservice_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

func person(sub string) authplugintest.IdPUser {
	return authplugintest.IdPUser{Sub: sub, Username: sub, Email: sub + "@example.com", EmailVerified: true, Name: sub}
}

// start runs the start of the instance and the browser step at its IdP, and returns the input of
// the callback.
func (w *world) start(t *testing.T, o oidcIdP, sub string) (login.CallbackInput, login.RedirectStarted) {
	t.Helper()
	started, err := w.flow.StartRedirect(w.ctx(), login.RedirectInput{Slug: o.inst.Slug, RedirectTo: "/projects"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(started.Redirect.URL, o.idp.AuthorizationURL()) {
		t.Fatalf("redirect = %q", started.Redirect.URL)
	}
	q := o.idp.Authorize(t, started.Redirect.URL, person(sub))
	return login.CallbackInput{Slug: o.inst.Slug, Method: http.MethodGet, Query: q, Start: started.Start.Value}, started
}

func TestTwoOIDCInstancesEachLogInAndGetASessionCookie(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", nil)
	b := w.addOIDC(t, "corp-b", "bob", nil)
	for _, c := range []struct {
		o   oidcIdP
		sub string
	}{{a, "alice"}, {b, "bob"}} {
		in, _ := w.start(t, c.o, c.sub)
		got, err := w.flow.Callback(w.ctx(), in)
		if err != nil {
			t.Fatalf("%s: %v", c.o.inst.Slug, err)
		}
		if got.Location != "/projects" || got.Result.Step.Status != login.StatusAuthenticated || got.Result.Session == nil || got.Result.Session.Value == "" {
			t.Errorf("%s: result = %+v", c.o.inst.Slug, got)
		}
	}
}

func TestACallbackWithAnotherStateOrAnotherBrowsersCookieIsRejected(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", nil)
	in, _ := w.start(t, a, "alice")

	other := in
	other.Query = url.Values{"code": in.Query["code"], "state": {"another-state"}}
	if _, err := w.flow.Callback(w.ctx(), other); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("another state: %v", err)
	}
	_, second := w.start(t, a, "alice")
	cross := in
	cross.Start = second.Start.Value
	if _, err := w.flow.Callback(w.ctx(), cross); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("another browser's cookie: %v", err)
	}
	// The failed tries used nothing up: the right browser still logs in once.
	if _, err := w.flow.Callback(w.ctx(), in); err != nil {
		t.Fatalf("the right callback: %v", err)
	}
	if _, err := w.flow.Callback(w.ctx(), in); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a replayed callback: %v", err)
	}
}

func TestAWrongNonceOrAnExpiredIDTokenIsRejected(t *testing.T) {
	for name, mod := range map[string]func(*authplugintest.FakeIdP){
		"nonce":   func(p *authplugintest.FakeIdP) { p.Nonce = "not-the-nonce" },
		"expired": func(p *authplugintest.FakeIdP) { p.ExpiredIDToken = true },
	} {
		w := newWorld(t)
		a := w.addOIDC(t, "corp-a", "alice", nil)
		mod(a.idp)
		in, _ := w.start(t, a, "alice")
		_, err := w.flow.Callback(w.ctx(), in)
		if kindOf(t, err) != errcode.Unauthorized {
			t.Errorf("%s: kind = %q (%v)", name, kindOf(t, err), err)
		}
	}
}

func TestAnUnlinkedIdentityIsRefused(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", nil)
	in, _ := w.start(t, a, "stranger")
	if _, err := w.flow.Callback(w.ctx(), in); kindOf(t, err) != errcode.Unauthorized {
		t.Errorf("an unlinked identity: %v", err)
	}
}

func TestAnInactiveUserCannotLogInByARedirect(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", func(f *login.Facts) { f.Active = false })
	in, _ := w.start(t, a, "alice")
	if _, err := w.flow.Callback(w.ctx(), in); kindOf(t, err) != errcode.Forbidden {
		t.Errorf("an inactive user: %v", err)
	}
}

func TestRemainingStepsRedirectAndStateReturnsTheStep(t *testing.T) {
	w := newWorld(t)
	one := int32(1)
	a := w.addOIDC(t, "corp-a", "alice", func(f *login.Facts) { f.MaxConcurrentLogins = &one })
	first, _ := w.start(t, a, "alice")
	if _, err := w.flow.Callback(w.ctx(), first); err != nil {
		t.Fatal(err)
	}
	in, _ := w.start(t, a, "alice")
	got, err := w.flow.Callback(w.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Result.Step.Status != login.StatusSessionLimit || got.Result.Session != nil || got.Location != "/projects" {
		t.Fatalf("result = %+v, want a session_limit step and no session", got)
	}
	state, err := w.flow.State(w.ctx(), in.Start)
	if err != nil {
		t.Fatal(err)
	}
	if state.Step.Status != login.StatusSessionLimit || state.Step.Challenge == "" {
		t.Errorf("state = %+v", state)
	}
}

func TestABackchannelLogoutRevokesTheLoginSessionsOfTheIdentity(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", nil)
	b := w.addOIDC(t, "corp-b", "bob", nil)
	inA, _ := w.start(t, a, "alice")
	gotA, err := w.flow.Callback(w.ctx(), inA)
	if err != nil {
		t.Fatal(err)
	}
	inB, _ := w.start(t, b, "bob")
	gotB, err := w.flow.Callback(w.ctx(), inB)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"logout_token": {a.idp.LogoutToken("alice", "", "jti-1")}}
	if err := w.flow.BackchannelLogout(w.ctx(), "corp-a", form); err != nil {
		t.Fatal(err)
	}
	if !w.store.revoked(gotA.Result.Session.Value) || w.store.revoked(gotB.Result.Session.Value) {
		t.Errorf("revoked: a=%v b=%v, want only a", w.store.revoked(gotA.Result.Session.Value), w.store.revoked(gotB.Result.Session.Value))
	}
	// A token for another instance's IdP does not verify.
	bad := url.Values{"logout_token": {b.idp.LogoutToken("bob", "", "jti-2")}}
	if err := w.flow.BackchannelLogout(w.ctx(), "corp-a", bad); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a token of another IdP: %v", err)
	}
	if err := w.flow.BackchannelLogout(w.ctx(), "password", form); kindOf(t, err) != errcode.NotFound {
		t.Errorf("an instance that is no redirect method: %v", err)
	}
}

func TestStartRedirectChecksTheReturnAddressAndTheKind(t *testing.T) {
	w := newWorld(t)
	w.addOIDC(t, "corp-a", "alice", nil)
	for _, to := range []string{"//evil.example", "https://evil.example/", `/\evil`} {
		if _, err := w.flow.StartRedirect(w.ctx(), login.RedirectInput{Slug: "corp-a", RedirectTo: to}); kindOf(t, err) != errcode.InvalidInput {
			t.Errorf("%q: %v", to, err)
		}
	}
	if _, err := w.flow.StartRedirect(w.ctx(), login.RedirectInput{Slug: "corp-a", RedirectTo: "https://webui.example/home"}); err != nil {
		t.Errorf("a trusted origin: %v", err)
	}
	if _, err := w.flow.StartRedirect(w.ctx(), login.RedirectInput{Slug: "password"}); kindOf(t, err) != errcode.NotFound {
		t.Errorf("the password instance: %v", err)
	}
}

func TestARetryOfABackchannelLogoutAfterAStoreErrorIsNotAReplay(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", nil)
	in, _ := w.start(t, a, "alice")
	got, err := w.flow.Callback(w.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"logout_token": {a.idp.LogoutToken("alice", "", "jti-retry")}}
	w.store.revokeErr = errors.New("the database is down")
	if err := w.flow.BackchannelLogout(w.ctx(), "corp-a", form); kindOf(t, err) != errcode.Internal {
		t.Fatalf("a store error is %v, want internal", err)
	}
	if w.store.revoked(got.Result.Session.Value) {
		t.Fatal("the session was revoked by the failed call")
	}
	if err := w.flow.BackchannelLogout(w.ctx(), "corp-a", form); err != nil {
		t.Fatalf("the retry of the IdP is %v, want done", err)
	}
	if !w.store.revoked(got.Result.Session.Value) {
		t.Error("the retry did not revoke the session")
	}
	if err := w.flow.BackchannelLogout(w.ctx(), "corp-a", form); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a third send of a token that ended the session is %v, want a replay refusal", err)
	}
}

func TestABackchannelLogoutThatCannotReachTheIdPIs502(t *testing.T) {
	w := newWorld(t)
	a := w.addOIDC(t, "corp-a", "alice", nil)
	form := url.Values{"logout_token": {a.idp.LogoutToken("alice", "", "jti-down")}}
	a.idp.SetKeysDown(true)
	if err := w.flow.BackchannelLogout(w.ctx(), "corp-a", form); kindOf(t, err) != errcode.BadGateway {
		t.Errorf("the IdP keys down: %v, want a bad gateway", err)
	}
}

func TestStartRedirectOfAnIdPThatCannotBeReachedIs502(t *testing.T) {
	w := newWorld(t)
	o := w.addOIDC(t, "corp-a", "sub-a", nil)
	func() { defer o.idp.Server.Close() }()
	if _, err := w.flow.StartRedirect(w.ctx(), login.RedirectInput{Slug: "corp-a", RedirectTo: "/projects"}); kindOf(t, err) != errcode.BadGateway {
		t.Errorf("start with an unreachable IdP: %v, want 502", err)
	}
}

func TestAnOIDCLoginOfAUserWithTOTPAsksForTheCodeBeforeTheSession(t *testing.T) {
	w := newWorld(t)
	o := w.addOIDC(t, "corp-a", "alice", nil)
	w.store.totp[o.user] = &login.TOTPState{Activated: true, Key: totpKey}
	w.setTOTPActivated(o.user)
	in, _ := w.start(t, o, "alice")
	got, err := w.flow.Callback(w.ctx(), in)
	if err != nil || got.Result.Step.Status != login.StatusSecondFactorRequired || got.Result.Session != nil || got.Result.Step.Challenge == "" {
		t.Fatalf("callback = %+v, %v, want second_factor_required with a challenge and no session", got, err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: got.Result.Step.Challenge, Code: code("000000")}, in.Start); kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("a wrong code: %v, want 401", err)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: got.Result.Step.Challenge, Code: code(w.code(t, totpKey))}, in.Start)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v, want authenticated with a session", done, err)
	}
	revoked, err := w.flow.Logout(w.ctx(), done.Session.Value)
	if err != nil {
		t.Fatalf("the session does not log out: %v", err)
	}
	_ = revoked
}

func TestAnACRInTheAllowListSkipsTheSecondFactorOfAnOIDCLogin(t *testing.T) {
	w := newWorld(t)
	o := w.addOIDC(t, "corp-a", "alice", nil)
	w.store.totp[o.user] = &login.TOTPState{Activated: true, Key: totpKey}
	w.setTOTPActivated(o.user)
	w.allowACR(o, "mfa")
	o.idp.ACR = "mfa"
	in, _ := w.start(t, o, "alice")
	got, err := w.flow.Callback(w.ctx(), in)
	if err != nil || got.Result.Step.Status != login.StatusAuthenticated || got.Result.Session == nil {
		t.Fatalf("callback = %+v, %v, want a session: the ACR is in the allow list", got, err)
	}
	other := w.addOIDC(t, "corp-b", "bob", nil)
	w.setIdPRequiresSecondFactor(other)
	in, _ = w.start(t, other, "bob")
	if got, err := w.flow.Callback(w.ctx(), in); err != nil || got.Result.Step.Status != login.StatusSecondFactorSetup || got.Result.Step.TOTP == nil {
		t.Errorf("an instance that asks every user, with no ACR: %+v, %v, want the setup step", got, err)
	}
}
