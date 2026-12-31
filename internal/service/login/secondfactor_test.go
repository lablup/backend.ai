package loginservice_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

const totpKey = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

// enrolledUser adds a user that enrolled the key and returns its id.
func (w *world) enrolledUser(t *testing.T, name string, mod func(*login.Facts)) entity.UserID {
	t.Helper()
	id := w.addUser(t, name, "secret", func(f *login.Facts) {
		f.TOTPActivated = true
		if mod != nil {
			mod(f)
		}
	})
	w.store.totp[id] = &login.TOTPState{Activated: true, Key: totpKey}
	return id
}

// code is the right code of the key at the time of the world.
func (w *world) code(t *testing.T, key string) string {
	t.Helper()
	c, ok := login.TOTPCode(key, w.env.Clock.Now())
	if !ok {
		t.Fatal("the key is not base32")
	}
	return c
}

// nextStep moves the clock to the next time step, so a code of the step before is used up.
func (w *world) nextStep() { w.env.Clock.Set(w.env.Clock.Now().Add(login.TOTPPeriod)) }

func (w *world) ctxFrom(ip string) context.Context {
	return requestctx.WithClientIP(context.Background(), netip.MustParseAddr(ip))
}

func (w *world) passwordLogin(t *testing.T, ctx context.Context, name string) login.Result {
	t.Helper()
	got, err := w.flow.Login(ctx, login.Input{Slug: "password", Username: name, Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func code(s string) *string { return &s }

func TestAUserThatEnrolledTOTPLogsInWithTheSecondFactor(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	if first.Step.Status != login.StatusSecondFactorRequired || first.Session != nil || first.Start == nil || first.Step.Challenge == "" || first.Step.TOTP != nil {
		t.Fatalf("first = %+v, want second_factor_required with a challenge and no session", first)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}, first.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v; want authenticated with a session cookie", done, err)
	}
	if _, err := w.flow.Logout(w.ctx(), done.Session.Value); err != nil {
		t.Errorf("the issued session does not log out: %v", err)
	}
}

func TestASecondFactorStepNeedsACode(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	_, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge}, first.Start.Value)
	if kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("kind = %q, want invalid-input (%v)", kindOf(t, err), err)
	}
}

func TestAWrongCodeIs401AndLeavesTheChallengeToTryAgain(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	in := login.ContinueInput{Challenge: first.Step.Challenge, Code: code("000000")}
	if _, err := w.flow.Continue(w.ctx(), in, first.Start.Value); kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q, want unauthorized (%v)", kindOf(t, err), err)
	}
	in.Code = code(w.code(t, totpKey))
	done, err := w.flow.Continue(w.ctx(), in, first.Start.Value)
	if err != nil || done.Session == nil {
		t.Fatalf("the challenge was used up by a wrong code: %+v, %v", done, err)
	}
}

func TestTheLimitOfWrongCodesBlocksTheUserAndTheClientEvenForANewLogin(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	wrong := login.ContinueInput{Challenge: first.Step.Challenge, Code: code("000000")}
	for range failureLimit {
		if _, err := w.flow.Continue(w.ctx(), wrong, first.Start.Value); kindOf(t, err) != errcode.Unauthorized {
			t.Fatalf("want 401 under the limit, got %v", err)
		}
	}
	right := login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}
	if _, err := w.flow.Continue(w.ctx(), right, first.Start.Value); kindOf(t, err) != errcode.TooManyRequests {
		t.Fatalf("the right code after the limit: kind = %q (%v)", kindOf(t, err), err)
	}
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.TooManyRequests {
		t.Fatalf("a new login after the limit: kind = %q, want too-many-requests (%v)", kindOf(t, err), err)
	}
	// The count is by the user and the client address: another address is not blocked.
	other := w.passwordLogin(t, w.ctxFrom("198.51.100.7"), "alice")
	if other.Step.Status != login.StatusSecondFactorRequired {
		t.Errorf("another client address: status = %q", other.Step.Status)
	}
}

func TestAnotherUserIsNotBlockedByTheFailuresOfAUser(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	w.enrolledUser(t, "bob", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	for range failureLimit {
		_, _ = w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code("000000")}, first.Start.Value)
	}
	if got := w.passwordLogin(t, w.ctx(), "bob"); got.Step.Status != login.StatusSecondFactorRequired {
		t.Fatalf("bob: status = %q", got.Step.Status)
	}
}

func TestAcceptedCodeClearsTheCountOfWrongCodes(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	for range failureLimit - 1 {
		_, _ = w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code("000000")}, first.Start.Value)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}, first.Start.Value); err != nil {
		t.Fatal(err)
	}
	w.nextStep()
	second := w.passwordLogin(t, w.ctx(), "alice")
	for range failureLimit - 1 {
		if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: second.Step.Challenge, Code: code("000000")}, second.Start.Value); kindOf(t, err) != errcode.Unauthorized {
			t.Fatalf("the count was not cleared: %v", err)
		}
	}
}

func TestACodeIsUsedOnce(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	used := w.code(t, totpKey)
	first := w.passwordLogin(t, w.ctx(), "alice")
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: &used}, first.Start.Value); err != nil {
		t.Fatal(err)
	}
	second := w.passwordLogin(t, w.ctx(), "alice")
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: second.Step.Challenge, Code: &used}, second.Start.Value); kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("the code of a used step: kind = %q (%v)", kindOf(t, err), err)
	}
}

func TestTheChallengeOfASecondFactorStepIsUsedOnce(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	in := login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}
	if _, err := w.flow.Continue(w.ctx(), in, first.Start.Value); err != nil {
		t.Fatal(err)
	}
	w.nextStep()
	in.Code = code(w.code(t, totpKey))
	if _, err := w.flow.Continue(w.ctx(), in, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("the used challenge: kind = %q (%v)", kindOf(t, err), err)
	}
}

func TestAnInstanceThatAsksForASecondFactorEnrollsAUserThatHasNone(t *testing.T) {
	w := newWorld(t)
	w.store.instances[0].RequireSecondFactor = true
	id := w.addUser(t, "alice", "secret", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	if first.Step.Status != login.StatusSecondFactorSetup || first.Session != nil || first.Step.TOTP == nil || first.Step.TOTP.Secret == "" || first.Step.TOTP.URI == "" {
		t.Fatalf("first = %+v, want second_factor_setup_required with a key to enroll", first)
	}
	key := first.Step.TOTP.Secret
	if w.store.totp[id] != nil {
		t.Error("the key was stored before a code of it was entered")
	}
	wrong := login.ContinueInput{Challenge: first.Step.Challenge, Code: code("000000")}
	if _, err := w.flow.Continue(w.ctx(), wrong, first.Start.Value); kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("a wrong code at the setup: %v", err)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, key))}, first.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v; want authenticated with a session cookie", done, err)
	}
	if st := w.store.totp[id]; st == nil || !st.Activated || st.Key != key {
		t.Fatalf("the key was not enrolled: %+v", st)
	}
	w.nextStep()
	again := w.passwordLogin(t, w.ctx(), "alice")
	if again.Step.Status != login.StatusSecondFactorRequired {
		t.Errorf("the next login: status = %q, want second_factor_required", again.Step.Status)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: again.Step.Challenge, Code: code(w.code(t, key))}, again.Start.Value); err != nil {
		t.Errorf("the next login with a code of the enrolled key: %v", err)
	}
}

func TestTheStateOfASetupStepCarriesTheSameKey(t *testing.T) {
	w := newWorld(t)
	w.store.instances[0].RequireSecondFactor = true
	w.addUser(t, "alice", "secret", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	state, err := w.flow.State(w.ctx(), first.Start.Value)
	if err != nil || state.Step.Status != login.StatusSecondFactorSetup || state.Step.TOTP == nil || state.Step.TOTP.Secret != first.Step.TOTP.Secret {
		t.Fatalf("state = %+v, %v; want the setup step with the key of the first answer", state, err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, first.Step.TOTP.Secret))}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("the reissued challenge replaced the first: %v", err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: state.Step.Challenge, Code: code(w.code(t, state.Step.TOTP.Secret))}, first.Start.Value); err != nil {
		t.Errorf("the reissued challenge: %v", err)
	}
}

func TestASetupStepOfAUserThatEnrolledSinceIsRefused(t *testing.T) {
	w := newWorld(t)
	w.store.instances[0].RequireSecondFactor = true
	id := w.addUser(t, "alice", "secret", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	w.store.totp[id] = &login.TOTPState{Activated: true, Key: totpKey}
	_, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, first.Step.TOTP.Secret))}, first.Start.Value)
	if kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("kind = %q, want invalid-input (%v)", kindOf(t, err), err)
	}
}

func TestTheSecondFactorComesBeforeThePasswordChange(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", func(f *login.Facts) { f.NeedPasswordChange = true })
	first := w.passwordLogin(t, w.ctx(), "alice")
	if first.Step.Status != login.StatusSecondFactorRequired {
		t.Fatalf("first = %+v", first)
	}
	second, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}, first.Start.Value)
	if err != nil || second.Step.Status != login.StatusPasswordChangeRequired || second.Session != nil {
		t.Fatalf("second = %+v, %v; want password_change_required", second, err)
	}
	newPassword := "better"
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: second.Step.Challenge, NewPassword: &newPassword}, first.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated {
		t.Fatalf("done = %+v, %v", done, err)
	}
}

func TestAnACRInTheAllowListSkipsTheSecondFactor(t *testing.T) {
	w := newWorld(t)
	inst := &w.store.instances[0]
	inst.RequireSecondFactor, inst.AllowedACRs = true, []string{"mfa"}
	enrolled := w.enrolledUser(t, "alice", nil)
	plain := w.addUser(t, "bob", "secret", nil)
	for _, tc := range []struct {
		name string
		user entity.UserID
		acr  string
		want login.Status
	}{
		{"an enrolled user with an ACR in the list", enrolled, "mfa", login.StatusAuthenticated},
		{"a user that is not enrolled with an ACR in the list", plain, "mfa", login.StatusAuthenticated},
		{"an enrolled user with another ACR", enrolled, "pwd", login.StatusSecondFactorRequired},
		{"a user that is not enrolled with no ACR", plain, "", login.StatusSecondFactorSetup},
	} {
		got, err := w.flow.VerifiedWithACR(w.ctx(), *inst, tc.user.String(), tc.acr)
		if err != nil || got.Step.Status != tc.want {
			t.Errorf("%s: got %+v, %v; want %s", tc.name, got.Step, err, tc.want)
		}
	}
}

func (w *world) actor(id entity.UserID) context.Context {
	u := requestctx.ActorUser{ID: id, Role: rbac.User}
	return requestctx.WithActor(w.ctx(), requestctx.UserActor(u, u))
}

func TestTheActingUserEnrollsActivatesAndDisablesItsKey(t *testing.T) {
	password := "secret"
	w := newWorld(t)
	id := w.addUser(t, "alice", "secret", nil)
	ctx := w.actor(id)
	enrollment, err := w.flow.EnrollTOTP(ctx, &password)
	if err != nil || enrollment.Secret == "" || enrollment.URI == "" {
		t.Fatalf("enroll = %+v, %v", enrollment, err)
	}
	if st := w.store.totp[id]; st == nil || st.Activated || st.Key != enrollment.Secret {
		t.Fatalf("the begun key: %+v", st)
	}
	// A key that is not activated asks no second factor of a login.
	if got := w.passwordLogin(t, w.ctx(), "alice"); got.Step.Status != login.StatusAuthenticated {
		t.Fatalf("login with a key not activated: %+v", got.Step)
	}
	if err := w.flow.ActivateTOTP(ctx, "000000"); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("a wrong code: kind = %q (%v)", kindOf(t, err), err)
	}
	if err := w.flow.ActivateTOTP(ctx, w.code(t, enrollment.Secret)); err != nil {
		t.Fatalf("activate: %v", err)
	}
	if _, err := w.flow.EnrollTOTP(ctx, &password); kindOf(t, err) != errcode.Conflict {
		t.Errorf("enroll after the activation: kind = %q (%v)", kindOf(t, err), err)
	}
	if err := w.flow.ActivateTOTP(ctx, w.code(t, enrollment.Secret)); kindOf(t, err) != errcode.Conflict {
		t.Errorf("activate twice: kind = %q (%v)", kindOf(t, err), err)
	}
	if got := w.passwordLogin(t, w.ctx(), "alice"); got.Step.Status != login.StatusSecondFactorRequired {
		t.Fatalf("login after the activation: %+v", got.Step)
	}
	// The code of the step the key was activated with is used up.
	if err := w.flow.DisableTOTP(ctx, w.code(t, enrollment.Secret)); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("disable with a used code: kind = %q (%v)", kindOf(t, err), err)
	}
	w.nextStep()
	if err := w.flow.DisableTOTP(ctx, w.code(t, enrollment.Secret)); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if err := w.flow.DisableTOTP(ctx, w.code(t, enrollment.Secret)); kindOf(t, err) != errcode.Conflict {
		t.Errorf("disable with no key: kind = %q (%v)", kindOf(t, err), err)
	}
	if got := w.passwordLogin(t, w.ctx(), "alice"); got.Step.Status != login.StatusAuthenticated {
		t.Errorf("login after the removal: %+v", got.Step)
	}
}

func TestTheEnrollmentTakesTheCurrentPasswordOfAUserThatHasOne(t *testing.T) {
	w := newWorld(t)
	id := w.addUser(t, "alice", "secret", nil)
	noPassword := w.addUser(t, "carol", "secret", func(f *login.Facts) { f.PasswordHash = nil })
	right, wrong, empty := "secret", "wrong", ""
	for _, tc := range []struct {
		name     string
		user     entity.UserID
		password *string
		want     errcode.Kind
	}{
		{"a wrong password", id, &wrong, errcode.InvalidInput},
		{"an empty password", id, &empty, errcode.InvalidInput},
		{"no password", id, nil, errcode.InvalidInput},
		{"a password for a user that has none", noPassword, &right, errcode.InvalidInput},
	} {
		if _, err := w.flow.EnrollTOTP(w.actor(tc.user), tc.password); kindOf(t, err) != tc.want {
			t.Errorf("%s: kind = %q (%v), want %q", tc.name, kindOf(t, err), err, tc.want)
		}
		if st := w.store.totp[tc.user]; st != nil {
			t.Errorf("%s: a key was stored: %+v", tc.name, st)
		}
	}
	// The wrong passwords above count under the limit of alice, so the right one is bob's.
	bob := w.addUser(t, "bob", "secret", nil)
	if _, err := w.flow.EnrollTOTP(w.actor(bob), &right); err != nil {
		t.Errorf("the right password: %v", err)
	}
	if _, err := w.flow.EnrollTOTP(w.actor(noPassword), nil); err != nil {
		t.Errorf("a user with no password and none sent: %v", err)
	}
}

func TestTheSelfServiceWritesNoLoginHistory(t *testing.T) {
	w := newWorld(t)
	id := w.enrolledUser(t, "alice", nil)
	ctx := w.actor(id)
	before := len(w.store.history)
	for range failureLimit {
		_ = w.flow.DisableTOTP(ctx, "000000")
	}
	if err := w.flow.DisableTOTP(ctx, "000000"); kindOf(t, err) != errcode.TooManyRequests {
		t.Fatalf("over the limit: kind = %q (%v)", kindOf(t, err), err)
	}
	if got := len(w.store.history); got != before {
		t.Errorf("history rows = %d, want %d: the self-service failures are no login failures", got, before)
	}
}

func TestTheTOTPOfAUserIsChangedByTheUserItself(t *testing.T) {
	password := "secret"
	w := newWorld(t)
	id := w.addUser(t, "alice", "secret", nil)
	other := w.addUser(t, "bob", "secret", nil)
	if _, err := w.flow.EnrollTOTP(w.ctx(), &password); kindOf(t, err) != errcode.Unauthorized {
		t.Errorf("no actor: kind = %q (%v)", kindOf(t, err), err)
	}
	actor := requestctx.ActorUser{ID: id, Role: rbac.User}
	actedAs := requestctx.ActorUser{ID: other, Role: rbac.User}
	ctx := requestctx.WithActor(w.ctx(), requestctx.UserActor(actor, actedAs))
	for name, err := range map[string]error{
		"activate": w.flow.ActivateTOTP(ctx, "123456"),
		"disable":  w.flow.DisableTOTP(ctx, "123456"),
	} {
		if kindOf(t, err) != errcode.Forbidden {
			t.Errorf("%s on behalf of another user: kind = %q (%v)", name, kindOf(t, err), err)
		}
	}
	if _, err := w.flow.EnrollTOTP(ctx, &password); kindOf(t, err) != errcode.Forbidden {
		t.Errorf("enroll on behalf of another user: kind = %q (%v)", kindOf(t, err), err)
	}
}

func TestWrongCodesOfTheSelfServiceCountAgainstTheSameLimit(t *testing.T) {
	w := newWorld(t)
	id := w.enrolledUser(t, "alice", nil)
	ctx := w.actor(id)
	for range failureLimit {
		if err := w.flow.DisableTOTP(ctx, "000000"); kindOf(t, err) != errcode.InvalidInput {
			t.Fatalf("want 400 under the limit, got %v", err)
		}
	}
	if err := w.flow.DisableTOTP(ctx, w.code(t, totpKey)); kindOf(t, err) != errcode.TooManyRequests {
		t.Fatalf("after the limit: kind = %q (%v)", kindOf(t, err), err)
	}
	if st := w.store.totp[id]; st == nil || !st.Activated {
		t.Errorf("the key was removed while blocked: %+v", st)
	}
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"}); kindOf(t, err) != errcode.TooManyRequests {
		t.Errorf("a login of the blocked user: kind = %q (%v)", kindOf(t, err), err)
	}
}

func TestWrongPasswordsOfTheEnrollmentCountAgainstTheSameLimit(t *testing.T) {
	w := newWorld(t)
	id := w.addUser(t, "alice", "secret", nil)
	ctx := w.actor(id)
	wrong := "wrong"
	for range failureLimit {
		if _, err := w.flow.EnrollTOTP(ctx, &wrong); kindOf(t, err) != errcode.InvalidInput {
			t.Fatalf("want 400 under the limit, got %v", err)
		}
	}
	right := "secret"
	if _, err := w.flow.EnrollTOTP(ctx, &right); kindOf(t, err) != errcode.TooManyRequests {
		t.Errorf("over the limit with the right password: kind = %q (%v)", kindOf(t, err), err)
	}
	if st := w.store.totp[id]; st != nil {
		t.Errorf("a key was stored while blocked: %+v", st)
	}
}

func TestAFailureToWriteTheChangeIsInternalAndCountsNothing(t *testing.T) {
	w := newWorld(t)
	id := w.enrolledUser(t, "alice", nil)
	ctx := w.actor(id)
	w.store.totpErr = errors.New("commit failed")
	for range failureLimit + 1 {
		if err := w.flow.DisableTOTP(ctx, "000000"); kindOf(t, err) != errcode.Internal {
			t.Fatalf("a failure to write: kind = %q (%v), want Internal", kindOf(t, err), err)
		}
	}
	w.store.totpErr = nil
	if err := w.flow.DisableTOTP(ctx, "000000"); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("after the failures: kind = %q (%v), want a wrong code that is not blocked", kindOf(t, err), err)
	}
}

func TestARefusedOwnReadOfATOTPChangeIsForbiddenAndWritesNothing(t *testing.T) {
	password := "secret"
	for name, refuse := range map[string]func(*world, entity.UserID){
		"the user":  func(w *world, id entity.UserID) { w.store.noRead = map[entity.UserID]bool{id: true} },
		"the block": func(w *world, id entity.UserID) { w.failures.noRead = map[entity.UserID]bool{id: true} },
	} {
		w := newWorld(t)
		id := w.addUser(t, "alice", "secret", nil)
		refuse(w, id)
		ctx := w.actor(id)
		_, enrollErr := w.flow.EnrollTOTP(ctx, &password)
		for change, err := range map[string]error{
			"enroll":   enrollErr,
			"activate": w.flow.ActivateTOTP(ctx, "000000"),
			"disable":  w.flow.DisableTOTP(ctx, "000000"),
		} {
			if kindOf(t, err) != errcode.Forbidden {
				t.Errorf("%s with a refused read of %s: kind = %q (%v), want Forbidden", change, name, kindOf(t, err), err)
			}
		}
		if w.store.totpWrites != 0 {
			t.Errorf("a refused read of %s reached %d writes", name, w.store.totpWrites)
		}
	}
}

func TestALoginDoesNotReadAsTheActingUser(t *testing.T) {
	w := newWorld(t)
	w.enrolledUser(t, "alice", nil)
	first := w.passwordLogin(t, w.ctx(), "alice")
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, Code: code(w.code(t, totpKey))}, first.Start.Value); err != nil {
		t.Fatal(err)
	}
	if w.store.ownReads != 0 || w.failures.ownChecks != 0 {
		t.Errorf("own reads = %d, own checks = %d, want none on the login path", w.store.ownReads, w.failures.ownChecks)
	}
}
