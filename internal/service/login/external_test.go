package loginservice_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// addExternal adds an enabled instance of the kind external.
func (w *world) addExternal(t *testing.T) {
	t.Helper()
	settings, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	w.store.instances = append(w.store.instances, login.Instance{
		ID: entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7())), Slug: "dir", Name: "Directory", Kind: externalKind, Enabled: true, Settings: settings,
	})
}

func (w *world) linked(t *testing.T, name string, mod func(*login.Facts)) entity.UserID {
	t.Helper()
	id := w.addUser(t, "local-"+name, "unused", mod)
	w.identities.set("sub-"+name, login.Resolved{Kind: login.ResolvedUser, UserID: id})
	return id
}

func TestAnExternalLoginLinksTheIdentityAndCreatesTheSession(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	id := w.linked(t, extOK, nil)
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Step.Status != login.StatusAuthenticated || got.Session == nil {
		t.Fatalf("result = %+v, want a session", got)
	}
	if n := len(w.store.activeOf(id, w.env.Clock.Now())); n != 1 {
		t.Errorf("sessions of the linked user = %d, want 1", n)
	}
	if len(w.identities.seen) != 1 || w.identities.seen[0].Subject != "sub-"+extOK || w.identities.seen[0].Profile.Email != extOK+"@example.org" {
		t.Errorf("the resolver saw %+v", w.identities.seen)
	}
}

func TestAWrongPasswordAtAnExternalMethodIs401AndIsCountedByTheNameEntered(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	// A user of the database has the name entered at the directory: the failure is not its.
	w.addUser(t, extOK, "secret", nil)
	for range failureLimit {
		_, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "nope"})
		if kindOf(t, err) != errcode.Unauthorized {
			t.Fatalf("kind = %q, want unauthorized (%v)", kindOf(t, err), err)
		}
	}
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
	if kindOf(t, err) != errcode.TooManyRequests {
		t.Fatalf("kind = %q, want too-many-requests after the limit", kindOf(t, err))
	}
	// The attempts name no user of the database, so no history row is written.
	if len(w.store.history) != 0 {
		t.Errorf("history = %+v", w.store.history)
	}
}

func TestAnIdentityTheInstanceDeniesIs401AndAnUnavailableMethodIs502(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"}); kindOf(t, err) != errcode.Unauthorized {
		t.Errorf("a denied identity: kind = %q (%v), want unauthorized", kindOf(t, err), err)
	}
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extDown, Password: "pw"}); kindOf(t, err) != errcode.BadGateway {
		t.Errorf("an unavailable method: kind = %q, want bad gateway", kindOf(t, err))
	}
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extDeny, Password: "pw"}); kindOf(t, err) != errcode.Forbidden {
		t.Errorf("a rejected account: kind = %q, want forbidden", kindOf(t, err))
	}
}

func TestTheRuleOfWhoLogsInAppliesToALinkedUser(t *testing.T) {
	tests := map[string]func(*login.Facts){
		"an inactive user":         func(f *login.Facts) { f.Active = false },
		"a user that is not ready": func(f *login.Facts) { f.Ready = false },
		"an unverified email":      func(f *login.Facts) { f.EmailVerified = false },
	}
	for name, mod := range tests {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.addExternal(t)
			id := w.linked(t, extOK, mod)
			_, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
			if kindOf(t, err) != errcode.Forbidden {
				t.Fatalf("kind = %q, want forbidden (%v)", kindOf(t, err), err)
			}
			if n := len(w.store.activeOf(id, w.env.Clock.Now())); n != 0 {
				t.Errorf("a session exists: %d", n)
			}
			if len(w.store.history) != 1 || w.store.history[0].UserID != id || w.store.history[0].Result != login.HistoryUserInactive {
				t.Errorf("history = %+v", w.store.history)
			}
		})
	}
}

func TestAUserThatWaitsForApprovalOrIsInactiveAtTheInstanceIs403(t *testing.T) {
	for _, kind := range []login.ResolvedKind{login.ResolvedInactive, login.ResolvedApprovalPending} {
		w := newWorld(t)
		w.addExternal(t)
		id := w.addUser(t, "local", "unused", nil)
		w.identities.set("sub-"+extOK, login.Resolved{Kind: kind, UserID: id})
		_, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
		if kindOf(t, err) != errcode.Forbidden {
			t.Errorf("%s: kind = %q (%v), want forbidden", kind, kindOf(t, err), err)
		}
		if len(w.store.history) != 1 || w.store.history[0].Result != login.HistoryUserInactive {
			t.Errorf("%s: history = %+v", kind, w.store.history)
		}
	}
}

func TestALinkRequiredIdentityOfACredentialMethodAsksToLink(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	w.identities.set("sub-"+extOK, login.Resolved{Kind: login.ResolvedLinkRequired})
	res, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
	if err != nil || res.Step.Status != login.StatusLinkRequired || res.Step.Link == nil || res.Start == nil {
		t.Fatalf("login = %+v, %v, want a link_required step with the start cookie", res, err)
	}
}

func TestAMethodThatNeedsInputAsksAndContinuesWithTheChallenge(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	w.linked(t, extInput, nil)
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extInput, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Step.Status != login.StatusInputRequired || first.Step.Challenge == "" || first.Start == nil || first.Session != nil {
		t.Fatalf("first = %+v, want input_required with a challenge and a start cookie", first)
	}
	if first.Step.Prompt != "enter the code" || len(first.Step.Fields) != 1 || first.Step.Fields[0].Name != "otp" {
		t.Errorf("the step asks %q %+v", first.Step.Prompt, first.Step.Fields)
	}
	// login/state shows the fields again with a new challenge.
	state, err := w.flow.State(w.ctx(), first.Start.Value)
	if err != nil || state.Step.Status != login.StatusInputRequired || len(state.Step.Fields) != 1 || state.Step.Prompt != "enter the code" {
		t.Fatalf("state = %+v, %v", state, err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Inputs: map[string]string{"otp": extCode}}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("the earlier challenge still works: %v", err)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: state.Step.Challenge, Inputs: map[string]string{"otp": extCode}}, first.Start.Value)
	if err != nil {
		t.Fatal(err)
	}
	if done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, want a session", done)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: state.Step.Challenge, Inputs: map[string]string{"otp": extCode}}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("the challenge was used twice: %v", err)
	}
}

func TestWrongInputIs401AndNeedsANewLoginAndAnotherBrowserCannotContinue(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	w.linked(t, extInput, nil)
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extInput, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	other := "another-browser-cookie-value-0000000000000000"
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Inputs: map[string]string{"otp": extCode}}, other); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("another browser continued: %v", err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a request with no inputs: kind = %q", kindOf(t, err))
	}
	_, err = w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Inputs: map[string]string{"otp": "0000"}}, first.Start.Value)
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("wrong input: kind = %q (%v), want unauthorized", kindOf(t, err), err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Inputs: map[string]string{"otp": extCode}}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a challenge that failed once works again: %v", err)
	}
}

func TestOnlyTheFieldsTheStepAskedForReachTheMethod(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	w.linked(t, extInput, nil)
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extInput, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Inputs: map[string]string{"otp": extCode, "role": "admin", "username": "root"}}, first.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated {
		t.Fatalf("done = %+v, %v; want the extra names dropped and the login to go on", done, err)
	}
}

func TestAMethodThatKeepsAskingEndsInA401AfterTheStepLimit(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	w.linked(t, extLoop, nil)
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extLoop, Password: "pw"})
	if err != nil || got.Step.Status != login.StatusInputRequired {
		t.Fatalf("first = %+v, %v", got, err)
	}
	start := got.Start.Value
	// The first request was step 1: the method may ask up to MaxInputSteps times in all.
	for step := 2; step <= login.DefaultMaxInputSteps; step++ {
		got, err = w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: got.Step.Challenge, Inputs: map[string]string{"otp": "again"}}, start)
		if err != nil || got.Step.Status != login.StatusInputRequired {
			t.Fatalf("step %d = %+v, %v; want another input_required", step, got, err)
		}
	}
	_, err = w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: got.Step.Challenge, Inputs: map[string]string{"otp": "again"}}, start)
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("past the limit: kind = %q (%v), want unauthorized", kindOf(t, err), err)
	}
}

// enrolled marks the user of a linked identity as one that enrolled the TOTP key.
func (w *world) enrolled(id entity.UserID) {
	w.store.totp[id] = &login.TOTPState{Activated: true, Key: totpKey}
}

func TestAUserWithATOTPKeyIsAskedForTheCodeAfterAnExternalCredential(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	id := w.linked(t, extOK, func(f *login.Facts) { f.TOTPActivated = true })
	w.enrolled(id)
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Step.Status != login.StatusSecondFactorRequired || first.Session != nil || first.Start == nil || first.Step.Challenge == "" {
		t.Fatalf("first = %+v, want second_factor_required with no session", first)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}, first.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v; want a session", done, err)
	}
}

func TestTheSecondFactorFollowsTheInputOfAnExternalMethod(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	id := w.linked(t, extInput, func(f *login.Facts) { f.TOTPActivated = true })
	w.enrolled(id)
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extInput, Password: "pw"})
	if err != nil || first.Step.Status != login.StatusInputRequired {
		t.Fatalf("first = %+v, %v; want input_required", first, err)
	}
	second, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Inputs: map[string]string{"otp": extCode}}, first.Start.Value)
	if err != nil || second.Step.Status != login.StatusSecondFactorRequired || second.Session != nil {
		t.Fatalf("second = %+v, %v; want second_factor_required", second, err)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: second.Step.Challenge, Code: code(w.code(t, totpKey))}, first.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v; want a session", done, err)
	}
}

func TestAnInstanceThatRequiresTheSecondFactorAsksAnExternalUserToEnrollAndAnAllowedACRSkipsIt(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	last := len(w.store.instances) - 1
	w.store.instances[last].RequireSecondFactor = true
	w.store.instances[last].AllowedACRs = []string{"mfa"}
	w.linked(t, extOK, nil)
	w.linked(t, extACR, nil)
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extOK, Password: "pw"})
	if err != nil || got.Step.Status != login.StatusSecondFactorSetup || got.Step.TOTP == nil || got.Session != nil {
		t.Fatalf("got = %+v, %v; want second_factor_setup_required with a key", got, err)
	}
	skipped, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extACR, Password: "pw"})
	if err != nil || skipped.Step.Status != login.StatusAuthenticated || skipped.Session == nil {
		t.Fatalf("skipped = %+v, %v; want a session for the allowed ACR", skipped, err)
	}
}

func TestAnIdentityLinkedByThisLoginDoesNotSkipTheSecondFactorByItsACR(t *testing.T) {
	w := newWorld(t)
	w.addExternal(t)
	last := len(w.store.instances) - 1
	w.store.instances[last].AllowedACRs = []string{"mfa"}
	id := w.linked(t, extACR, func(f *login.Facts) { f.TOTPActivated = true })
	w.enrolled(id)
	// A login of an identity that was linked before uses the ACR.
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extACR, Password: "pw"})
	if err != nil || got.Step.Status != login.StatusAuthenticated {
		t.Fatalf("already linked = %+v, %v; want a session for the allowed ACR", got, err)
	}
	// The login that links it asks the code of the existing account.
	w.identities.set("sub-"+extACR, login.Resolved{Kind: login.ResolvedUser, UserID: id, Linked: true})
	got, err = w.flow.Login(w.ctx(), login.Input{Slug: "dir", Username: extACR, Password: "pw"})
	if err != nil || got.Step.Status != login.StatusSecondFactorRequired || got.Session != nil {
		t.Fatalf("newly linked = %+v, %v; want second_factor_required", got, err)
	}
}
