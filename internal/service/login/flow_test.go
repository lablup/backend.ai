package loginservice_test

import (
	"crypto/rand"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

func kindOf(t *testing.T, err error) errcode.Kind {
	t.Helper()
	if err == nil {
		return ""
	}
	k, ok := errcode.KindOf(err)
	if !ok {
		t.Fatalf("error %v carries no errcode kind", err)
	}
	return k
}

func TestPasswordLoginWithTheRightPasswordCreatesTheSession(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", nil)
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Step.Status != login.StatusAuthenticated || got.Session == nil || got.Session.Value == "" {
		t.Fatalf("result = %+v, want an authenticated step with a session cookie", got)
	}
	if got.Start != nil || got.Step.Challenge != "" {
		t.Errorf("an authenticated step carries a start cookie or a challenge: %+v", got)
	}
	if _, err := w.flow.Logout(w.ctx(), got.Session.Value); err != nil {
		t.Errorf("the issued session does not log out: %v", err)
	}
}

func TestAWrongPasswordAndAnUnknownUserAreTheSame401(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", nil)
	_, wrong := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "nope"})
	_, unknown := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "nobody", Password: "nope"})
	_, noInstance := w.flow.Login(w.ctx(), login.Input{Slug: "missing", Username: "alice", Password: "secret"})
	for name, err := range map[string]error{"wrong": wrong, "unknown": unknown, "no instance": noInstance} {
		if kindOf(t, err) != errcode.Unauthorized {
			t.Errorf("%s: kind = %q, want unauthorized (%v)", name, kindOf(t, err), err)
		}
	}
	if wrong.Error() != unknown.Error() {
		t.Errorf("the messages differ: %q and %q", wrong, unknown)
	}
}

func TestTheFailureLimitAnswers429EvenForTheRightPassword(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", nil)
	for range failureLimit {
		if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "nope"}); kindOf(t, err) != errcode.Unauthorized {
			t.Fatalf("want 401 under the limit, got %v", err)
		}
	}
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.TooManyRequests {
		t.Fatalf("kind = %q, want too-many-requests (%v)", kindOf(t, err), err)
	}
}

func TestASuccessClearsTheFailureCount(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", nil)
	for range failureLimit - 1 {
		_, _ = w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "nope"})
	}
	if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	for range failureLimit - 1 {
		if _, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "nope"}); kindOf(t, err) != errcode.Unauthorized {
			t.Fatalf("the count was not cleared: %v", err)
		}
	}
}

func TestAnInactiveUserIsRejectedWith403(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.Active = false })
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Forbidden {
		t.Fatalf("kind = %q, want forbidden (%v)", kindOf(t, err), err)
	}
}

func TestAChallengeInALoginRequestIsRefused(t *testing.T) {
	w := newWorld(t)
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "a", Password: "b", Challenge: "c"})
	if kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("kind = %q, want invalid-input", kindOf(t, err))
	}
}

func TestWhileThePasswordInstanceIsDisabledOnlyASuperadminLogsIn(t *testing.T) {
	w := newWorld(t)
	w.store.instances[0].Enabled = false
	w.addUser(t, "root", "secret", func(f *login.Facts) { f.IsSuperadmin = true })
	w.addUser(t, "alice", "secret", nil)
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "root", Password: "secret"})
	if err != nil || got.Step.Status != login.StatusAuthenticated {
		t.Fatalf("the superadmin does not log in: %+v, %v", got, err)
	}
	_, err = w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q, want unauthorized for a user", kindOf(t, err))
	}
	options, err := w.flow.LoginOptions(w.ctx())
	if err != nil || len(options) != 0 {
		t.Errorf("a disabled instance is listed: %+v, %v", options, err)
	}
}

func TestAUserWhoMustChangeThePasswordGoesThroughTheStep(t *testing.T) {
	w := newWorld(t)
	id := w.addUser(t, "alice", "secret", func(f *login.Facts) { f.NeedPasswordChange = true })
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Step.Status != login.StatusPasswordChangeRequired || first.Step.Challenge == "" || first.Start == nil || first.Session != nil {
		t.Fatalf("first = %+v, want a password_change_required step with a challenge and a start cookie", first)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("a step without new_password: %v", err)
	}
	same := "secret"
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &same}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("the current password as the new one: %v", err)
	}
	next := "better"
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, first.Start.Value)
	if err != nil {
		t.Fatal(err)
	}
	if done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v", done)
	}
	facts, _, _ := w.store.UserByID(w.ctx(), id)
	if facts.NeedPasswordChange || !login.VerifyPassword(*facts.PasswordHash, "better") {
		t.Errorf("the password was not changed: %+v", facts)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("a challenge is used twice: %v", err)
	}
}

func TestAChallengeWithAnotherBrowsersStartCookieYieldsNothing(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.NeedPasswordChange = true })
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	otherSecret, err := login.NewSecret(rand.Reader)
	other := otherSecret.Value
	if err != nil {
		t.Fatal(err)
	}
	next := "better"
	got, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, other)
	if kindOf(t, err) != errcode.InvalidInput || got.Step.Challenge != "" || got.Session != nil {
		t.Fatalf("got %+v, %v; want an invalid challenge", got, err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, ""); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("no start cookie: %v", err)
	}
	if _, err := w.flow.State(w.ctx(), other); kindOf(t, err) != errcode.NotFound {
		t.Errorf("the state of another browser: %v", err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, first.Start.Value); err != nil {
		t.Errorf("the right browser lost its challenge to the wrong one: %v", err)
	}
}

func TestAnExpiredChallengeIsRefused(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.NeedPasswordChange = true })
	first, _ := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	w.env.Clock.Set(w.env.Clock.Now().Add(login.DefaultOptions().ChallengeTTL + 1))
	next := "better"
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("an expired challenge: %v", err)
	}
}

func TestStateReissuesTheChallenge(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.NeedPasswordChange = true })
	first, _ := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	state, err := w.flow.State(w.ctx(), first.Start.Value)
	if err != nil {
		t.Fatal(err)
	}
	if state.Step.Status != login.StatusPasswordChangeRequired || state.Step.Challenge == "" || state.Step.Challenge == first.Step.Challenge {
		t.Fatalf("state = %+v", state)
	}
	next := "better"
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}, first.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Errorf("the earlier challenge still works: %v", err)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: state.Step.Challenge, NewPassword: &next}, first.Start.Value); err != nil {
		t.Errorf("the reissued challenge does not work: %v", err)
	}
}

func TestTheSessionLimitAsksWhichSessionsToEnd(t *testing.T) {
	w := newWorld(t)
	one := int32(1)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.MaxConcurrentLogins = &one })
	in := login.Input{Slug: "password", Username: "alice", Password: "secret"}
	first, err := w.flow.Login(w.ctx(), in)
	if err != nil || first.Step.Status != login.StatusAuthenticated {
		t.Fatalf("first login: %+v, %v", first, err)
	}
	second, err := w.flow.Login(w.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	if second.Step.Status != login.StatusSessionLimit || len(second.Step.Sessions) != 1 || second.Start == nil {
		t.Fatalf("second = %+v, want a session_limit step with the held session", second)
	}
	if _, err := w.flow.Continue(w.ctx(), login.ContinueInput{Challenge: second.Step.Challenge}, second.Start.Value); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("a session_limit step without end_session_ids: %v", err)
	}
	done, err := w.flow.Continue(w.ctx(), login.ContinueInput{
		Challenge: second.Step.Challenge, EndSessionIDs: []entity.LoginSessionID{second.Step.Sessions[0].ID},
	}, second.Start.Value)
	if err != nil || done.Step.Status != login.StatusAuthenticated || done.Session == nil {
		t.Fatalf("done = %+v, %v", done, err)
	}
	if _, err := w.flow.Logout(w.ctx(), first.Session.Value); kindOf(t, err) != errcode.Unauthorized {
		t.Errorf("the ended session still logs out: %v", err)
	}
}

func TestATOTPUserFailsClosed(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.TOTPActivated = true })
	got, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.NotImplemented || got.Session != nil {
		t.Fatalf("got %+v, %v; want not-implemented and no session", got, err)
	}
}

func TestLogoutOfAnUnknownSessionIs401(t *testing.T) {
	w := newWorld(t)
	for _, value := range []string{"", "not-hex"} {
		if _, err := w.flow.Logout(w.ctx(), value); kindOf(t, err) != errcode.Unauthorized {
			t.Errorf("logout(%q): %v", value, err)
		}
	}
}

func TestDiscoverDoesNotDependOnTheUser(t *testing.T) {
	w := newWorld(t)
	w.store.instances = append(w.store.instances, login.Instance{
		ID: entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7())), Slug: "password2", Kind: "password", Enabled: true, EmailDomains: []string{"example.com"},
	})
	got, err := w.flow.Discover(w.ctx(), "someone@Example.com")
	if err != nil || got == nil || *got != "password2" {
		t.Fatalf("got %v, %v", got, err)
	}
	if none, err := w.flow.Discover(w.ctx(), "someone@other.org"); err != nil || none != nil {
		t.Fatalf("got %v, %v", none, err)
	}
}

func TestLoginOptionsListThePasswordForm(t *testing.T) {
	w := newWorld(t)
	options, err := w.flow.LoginOptions(w.ctx())
	if err != nil || len(options) != 1 || options[0].Slug != "password" || options[0].Redirect {
		t.Fatalf("options = %+v, %v", options, err)
	}
}

func TestWhileThePasswordInstanceIsDisabledAnInactiveUserIs401(t *testing.T) {
	w := newWorld(t)
	w.store.instances[0].Enabled = false
	w.addUser(t, "off", "secret", func(f *login.Facts) { f.Active = false })
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "off", Password: "secret"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q, want unauthorized (%v)", kindOf(t, err), err)
	}
}

func TestAUsernameWithANULCharacterIs401(t *testing.T) {
	w := newWorld(t)
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "al\x00ice", Password: "secret"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q, want unauthorized (%v)", kindOf(t, err), err)
	}
}

func TestOfTwoContinuesOfOneChallengeOnlyOneSucceeds(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.NeedPasswordChange = true })
	first, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	const callers = 8
	next := "better"
	var (
		wg        sync.WaitGroup
		succeeded atomic.Int32
	)
	for range callers {
		wg.Go(func() {
			in := login.ContinueInput{Challenge: first.Step.Challenge, NewPassword: &next}
			if got, err := w.flow.Continue(w.ctx(), in, first.Start.Value); err == nil && got.Session != nil {
				succeeded.Add(1)
			}
		})
	}
	wg.Wait()
	if succeeded.Load() != 1 {
		t.Fatalf("%d continues succeeded, want 1", succeeded.Load())
	}
}

func TestAUserWhoIsGoneAtTheEndOfTheLoginIs401(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", nil)
	w.store.userGone = true
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q, want unauthorized (%v)", kindOf(t, err), err)
	}
}

func TestLoginOptionsFollowTheEnabledStateOfTheInstance(t *testing.T) {
	w := newWorld(t)
	for _, enabled := range []bool{false, true} {
		w.store.instances[0].Enabled = enabled
		options, err := w.flow.LoginOptions(w.ctx())
		if err != nil || (len(options) == 1) != enabled {
			t.Errorf("enabled = %v: options = %+v, %v", enabled, options, err)
		}
	}
}

func TestALimitOfZeroRefusesTheLoginWithAConflict(t *testing.T) {
	w := newWorld(t)
	zero := int32(0)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.MaxConcurrentLogins = &zero })
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Conflict {
		t.Fatalf("kind = %q, want conflict (%v)", kindOf(t, err), err)
	}
	if len(w.store.history) != 1 || w.store.history[0].Result != login.HistoryRejectedByPolicy {
		t.Errorf("history = %+v, want one rejected_by_policy row", w.store.history)
	}
}

func TestASlugWithANULCharacterIs401(t *testing.T) {
	w := newWorld(t)
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "pass\x00word", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("kind = %q, want unauthorized (%v)", kindOf(t, err), err)
	}
}

func TestAUserWithAnUnverifiedEmailIsRejectedAfterTheRightPassword(t *testing.T) {
	w := newWorld(t)
	w.addUser(t, "alice", "secret", func(f *login.Facts) { f.EmailVerified = false })
	_, err := w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "wrong"})
	if kindOf(t, err) != errcode.Unauthorized {
		t.Fatalf("a wrong password: kind = %q, want unauthorized (%v)", kindOf(t, err), err)
	}
	_, err = w.flow.Login(w.ctx(), login.Input{Slug: "password", Username: "alice", Password: "secret"})
	if kindOf(t, err) != errcode.Forbidden {
		t.Fatalf("kind = %q, want forbidden as for an inactive user (%v)", kindOf(t, err), err)
	}
	last := w.store.history[len(w.store.history)-1]
	if last.Result != login.HistoryUserInactive {
		t.Errorf("history = %+v, want failed_user_inactive", last)
	}
}
