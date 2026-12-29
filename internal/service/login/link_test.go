package loginservice_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	loginservice "github.com/lablup/backend.ai/internal/service/login"
)

// linkWorld is a world with an oidc instance of the policy reauth_link, the user bob with a
// password, and the IdP account `stranger` that is linked to nobody.
func linkWorld(t *testing.T) (*world, oidcIdP) {
	t.Helper()
	w := newWorld(t)
	o := w.addOIDCInstance(t, "corp")
	w.store.reauthLink[o.inst.ID.String()] = true
	w.addUser(t, "bob", "secret", nil)
	return w, o
}

// toLinkRequired runs the callback of the unlinked account and returns its step and its cookie.
func toLinkRequired(t *testing.T, w *world, o oidcIdP) (login.CallbackResult, string) {
	t.Helper()
	in, _ := w.start(t, o, "stranger")
	got, err := w.flow.Callback(w.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	return got, in.Start
}

func TestAnUnlinkedAccountUnderReauthLinkAsksToLogInToAnExistingAccount(t *testing.T) {
	w, o := linkWorld(t)
	got, start := toLinkRequired(t, w, o)
	step := got.Result.Step
	if step.Status != login.StatusLinkRequired || step.Challenge == "" || got.Result.Session != nil || got.Result.Start != nil || got.Location != "/projects" {
		t.Fatalf("result = %+v, want a link_required step with a challenge, no session and no new start cookie", got)
	}
	if step.Link == nil || step.Link.Issuer != o.idp.Issuer || step.Link.AccountName == nil || *step.Link.AccountName != "stranger" {
		t.Errorf("link = %+v, want the issuer and the account name", step.Link)
	}
	state, err := w.flow.State(w.ctx(), start)
	if err != nil || state.Step.Status != login.StatusLinkRequired || state.Step.Link == nil {
		t.Errorf("state = %+v, %v", state, err)
	}
}

func TestTheLinkIsMadeAfterLoggingInToTheExistingAccountAndConfirming(t *testing.T) {
	w, o := linkWorld(t)
	got, start := toLinkRequired(t, w, o)
	first := got.Result.Step.Challenge

	wrong, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "bob", Password: "nope", Challenge: first, Start: start})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("a wrong password: %+v, %v", wrong, err)
	}
	asked, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "bob", Password: "secret", Challenge: first, Start: start})
	if err != nil {
		t.Fatal(err)
	}
	if asked.Step.Status != login.StatusLinkRequired || asked.Step.Challenge == "" || asked.Session != nil || asked.Start != nil {
		t.Fatalf("asked = %+v, want a link_required step to confirm and no session", asked)
	}
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "bob", Password: "secret", Challenge: first, Start: start}); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("the first challenge was used again: %v", err)
	}
	yes := true
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, ConfirmLink: &yes}, start)
	if err != nil {
		t.Fatal(err)
	}
	if done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, want a session", done)
	}
	in, _ := w.start(t, o, "stranger")
	again, err := w.flow.Callback(w.ctx(), in)
	if err != nil || again.Result.Step.Status != login.StatusAuthenticated {
		t.Errorf("the linked account's next login = %+v, %v, want a session", again, err)
	}
}

func TestDecliningTheLinkEndsTheLoginAndLinksNothing(t *testing.T) {
	w, o := linkWorld(t)
	got, start := toLinkRequired(t, w, o)
	asked, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "bob", Password: "secret", Challenge: got.Result.Step.Challenge, Start: start})
	if err != nil {
		t.Fatal(err)
	}
	no := false
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, ConfirmLink: &no}, start); kindOf(t, err) != errcode.Forbidden {
		t.Fatalf("declining: %v, want 403", err)
	}
	in, _ := w.start(t, o, "stranger")
	if again, _ := w.flow.Callback(w.ctx(), in); again.Result.Step.Status != login.StatusLinkRequired {
		t.Errorf("the account is linked after declining: %+v", again)
	}
}

func TestALinkIsRefusedForTheWrongBrowserAndTheWrongStep(t *testing.T) {
	w, o := linkWorld(t)
	got, _ := toLinkRequired(t, w, o)
	other, _ := w.start(t, o, "someone")
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "bob", Password: "secret", Challenge: got.Result.Step.Challenge, Start: other.Start}); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("another browser's cookie: %v", err)
	}
	// The cookie of the unlinked step cannot confirm: no account is bound to it yet.
	yes := true
	got, start := toLinkRequired(t, w, o)
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: got.Result.Step.Challenge, ConfirmLink: &yes}, start); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a confirmation with no account: %v", err)
	}
	// A challenge of another kind of step is no link challenge.
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "bob", Password: "secret", Challenge: "nope", Start: start}); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("an unknown challenge: %v", err)
	}
}

func TestASuperadminIsNotLinked(t *testing.T) {
	w, o := linkWorld(t)
	w.addUser(t, "root", "secret", func(f *login.Facts) { f.IsSuperadmin = true })
	got, start := toLinkRequired(t, w, o)
	asked, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "root", Password: "secret", Challenge: got.Result.Step.Challenge, Start: start})
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, ConfirmLink: &yes}, start); kindOf(t, err) != errcode.Forbidden {
		t.Errorf("linking a superadmin: %v, want 403", err)
	}
}

func TestTheLinkOfAnIdPThatRequiresTheSecondFactorIsConfirmedAfterTheCode(t *testing.T) {
	w, o := linkWorld(t)
	w.setIdPRequiresSecondFactor(o)
	w.enrolledUser(t, "carol", nil)
	got, start := toLinkRequired(t, w, o)
	asked, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "carol", Password: "secret", Challenge: got.Result.Step.Challenge, Start: start})
	if err != nil || asked.Step.Status != login.StatusSecondFactorRequired || asked.Session != nil {
		t.Fatalf("asked = %+v, %v, want second_factor_required before the confirmation", asked, err)
	}
	yes := true
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, ConfirmLink: &yes}, start); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a confirmation before the code: %v, want 400", err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, Code: code("000000")}, start); kindOf(t, err) != errcode.Unauthorized {
		t.Errorf("a wrong code: %v, want 401", err)
	}
	confirm, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, Code: code(w.code(t, totpKey))}, start)
	if err != nil || confirm.Step.Status != login.StatusLinkRequired || confirm.Step.Link == nil || confirm.Session != nil {
		t.Fatalf("confirm = %+v, %v, want the link_required step to confirm and no session", confirm, err)
	}
	in, _ := w.start(t, o, "stranger")
	if again, _ := w.flow.Callback(w.ctx(), in); again.Result.Step.Status != login.StatusLinkRequired {
		t.Errorf("the account is linked before the confirmation: %+v", again)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: confirm.Step.Challenge, ConfirmLink: &yes}, start)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v, want a session", done, err)
	}
	in, _ = w.start(t, o, "stranger")
	next, err := w.flow.Callback(w.ctx(), in)
	if err != nil || next.Result.Step.Status != login.StatusSecondFactorRequired {
		t.Errorf("the linked account's next login = %+v, %v, want the second factor of the IdP instance", next, err)
	}
}

func TestTheACROfTheExternalIdentityDoesNotSkipTheSecondFactorOfTheExistingAccount(t *testing.T) {
	w, o := linkWorld(t)
	w.allowACR(o, "mfa")
	o.idp.ACR = "mfa"
	w.enrolledUser(t, "carol", nil)
	got, start := toLinkRequired(t, w, o)
	asked, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "carol", Password: "secret", Challenge: got.Result.Step.Challenge, Start: start})
	if err != nil || asked.Step.Status != login.StatusSecondFactorRequired || asked.Session != nil {
		t.Fatalf("asked = %+v, %v, want second_factor_required: an ACR of the IdP account must not skip the TOTP of the existing account", asked, err)
	}
}

func TestALoginToLinkTakesNoInputRequiredStep(t *testing.T) {
	w, o := linkWorld(t)
	w.addExternal(t)
	w.linked(t, extInput, nil)
	got, start := toLinkRequired(t, w, o)
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extInput, Password: "pw", Challenge: got.Result.Step.Challenge, Start: start})
	if kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("kind = %q, want invalid input (%v)", kindOf(t, err), err)
	}
	if len(w.store.sessions) != 0 {
		t.Errorf("a session was made without the link: %+v", w.store.sessions)
	}
}

func TestALimitOfZeroAfterTheLinkIsAConflictAndAtTheCallbackA403(t *testing.T) {
	w, o := linkWorld(t)
	zero := int32(0)
	w.addUser(t, "erin", "secret", func(f *login.Facts) { f.MaxConcurrentLogins = &zero })
	got, start := toLinkRequired(t, w, o)
	asked, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "erin", Password: "secret", Challenge: got.Result.Step.Challenge, Start: start})
	if err != nil || asked.Step.Status != login.StatusLinkRequired {
		t.Fatalf("asked = %+v, %v", asked, err)
	}
	yes := true
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: asked.Step.Challenge, ConfirmLink: &yes}, start); kindOf(t, err) != errcode.Conflict {
		t.Errorf("continue with a limit of 0: %v, want 409", err)
	}
	z := w.addOIDC(t, "corp-z", "zed", func(f *login.Facts) { f.MaxConcurrentLogins = &zero })
	in, _ := w.start(t, z, "zed")
	if _, err := w.flow.Callback(w.ctx(), in); kindOf(t, err) != errcode.Forbidden {
		t.Errorf("callback with a limit of 0: %v, want 403", err)
	}
}

func TestNewRequiresTheIdentities(t *testing.T) {
	w := newWorld(t)
	_, err := loginservice.New(loginservice.Deps{
		Store: w.store, Failures: w.failures, Methods: w.methods, Rand: w.env.Rand, Now: w.env.Clock.Now, Hasher: fakeHasher{t}, Bcrypt: fakeBcrypt{}, Options: login.DefaultOptions(),
	})
	if err == nil {
		t.Fatal("New with no Identities succeeded")
	}
}
