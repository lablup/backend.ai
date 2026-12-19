package authrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// fakeOps answers each operation with the value the test sets and records what it was given.
type fakeOps struct {
	options     []login.Option
	slug        *string
	result      login.Result
	err         error
	logout      string
	gotInput    login.Input
	gotCont     login.ContinueInput
	gotStart    string
	gotSess     string
	gotEmail    string
	enroll      login.TOTPEnrollment
	gotCode     string
	gotPassword *string
	gotCalls    []string
	// The redirect operations.
	started    login.RedirectStarted
	callback   login.CallbackResult
	gotRedir   login.RedirectInput
	gotCall    login.CallbackInput
	gotSlug    string
	gotBackFrm url.Values
}

func (f *fakeOps) LoginOptions(context.Context) ([]login.Option, error) { return f.options, f.err }

func (f *fakeOps) Discover(_ context.Context, email string) (*string, error) {
	f.gotEmail = email
	return f.slug, f.err
}

func (f *fakeOps) Login(_ context.Context, in login.Input) (login.Result, error) {
	f.gotInput = in
	return f.result, f.err
}

func (f *fakeOps) Continue(_ context.Context, in login.ContinueInput, start string) (login.Result, error) {
	f.gotCont, f.gotStart = in, start
	return f.result, f.err
}

func (f *fakeOps) State(_ context.Context, start string) (login.Result, error) {
	f.gotStart = start
	return f.result, f.err
}

func (f *fakeOps) EnrollTOTP(_ context.Context, password *string) (login.TOTPEnrollment, error) {
	f.gotPassword = password
	f.gotCalls = append(f.gotCalls, "enroll")
	return f.enroll, f.err
}

func (f *fakeOps) ActivateTOTP(_ context.Context, code string) error {
	f.gotCode = code
	f.gotCalls = append(f.gotCalls, "activate")
	return f.err
}

func (f *fakeOps) DisableTOTP(_ context.Context, code string) error {
	f.gotCode = code
	f.gotCalls = append(f.gotCalls, "disable")
	return f.err
}

func (f *fakeOps) Logout(_ context.Context, session string) (string, error) {
	f.gotSess = session
	return f.logout, f.err
}

func (f *fakeOps) StartRedirect(_ context.Context, in login.RedirectInput) (login.RedirectStarted, error) {
	f.gotRedir = in
	return f.started, f.err
}

func (f *fakeOps) Callback(_ context.Context, in login.CallbackInput) (login.CallbackResult, error) {
	f.gotCall = in
	return f.callback, f.err
}

func (f *fakeOps) BackchannelLogout(_ context.Context, slug string, form url.Values) error {
	f.gotSlug, f.gotBackFrm = slug, form
	return f.err
}

func post(ops *fakeOps, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	authrest.Mount(mux, "/api", ops, validate.New())
	req := httptest.NewRequest(http.MethodPost, "/api/v2/auth"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLoginIssuesTheSessionCookieAndEndsTheStartCookie(t *testing.T) {
	expires := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	ops := &fakeOps{result: login.Result{
		Step:    login.Step{Status: login.StatusAuthenticated},
		Session: &login.Cookie{Value: "session-value", Expires: expires},
	}}
	rec := post(ops, "/login", `{"slug":"password","username":"alice","password":"secret"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if ops.gotInput != (login.Input{Slug: "password", Username: "alice", Password: "secret"}) {
		t.Errorf("input = %+v", ops.gotInput)
	}
	session := cookieNamed(rec, authrest.SessionCookieName)
	if session == nil || session.Value != "session-value" || !session.HttpOnly || !session.Secure {
		t.Fatalf("session cookie = %+v", session)
	}
	if start := cookieNamed(rec, authrest.StartCookieName); start == nil || start.MaxAge >= 0 {
		t.Errorf("the start cookie is not expired: %+v", start)
	}
	var step struct {
		Status    string  `json:"status"`
		Challenge *string `json:"challenge"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &step); err != nil || step.Status != "authenticated" || step.Challenge != nil {
		t.Errorf("body = %s, %v", rec.Body, err)
	}
}

func TestAStepIssuesTheStartCookieAndTheChallenge(t *testing.T) {
	expires := time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC)
	ops := &fakeOps{result: login.Result{
		Step:  login.Step{Status: login.StatusPasswordChangeRequired, Challenge: "c1", ExpiresAt: &expires},
		Start: &login.Cookie{Value: "start-value", Expires: expires},
	}}
	rec := post(ops, "/login", `{"slug":"password","username":"alice","password":"secret"}`)
	start := cookieNamed(rec, authrest.StartCookieName)
	if start == nil || start.Value != "start-value" || start.Path != authrest.StartCookiePath || !start.HttpOnly {
		t.Fatalf("start cookie = %+v", start)
	}
	if cookieNamed(rec, authrest.SessionCookieName) != nil {
		t.Error("a step issued the session cookie")
	}
	if !strings.Contains(rec.Body.String(), `"challenge":"c1"`) {
		t.Errorf("body = %s", rec.Body)
	}
}

func TestContinueReadsTheStartCookieAndTheInput(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	ops := &fakeOps{result: login.Result{Step: login.Step{Status: login.StatusAuthenticated}, Session: &login.Cookie{Value: "s"}}}
	body := `{"challenge":"c1","new_password":"better","end_session_ids":["` + id.String() + `"]}`
	rec := post(ops, "/login/continue", body, &http.Cookie{Name: authrest.StartCookieName, Value: "start-value"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if ops.gotStart != "start-value" || ops.gotCont.Challenge != "c1" || ops.gotCont.NewPassword == nil || *ops.gotCont.NewPassword != "better" {
		t.Errorf("start = %q, input = %+v", ops.gotStart, ops.gotCont)
	}
	if len(ops.gotCont.EndSessionIDs) != 1 || ops.gotCont.EndSessionIDs[0] != entity.NewFieldID[entity.LoginSessionKind](id) {
		t.Errorf("end_session_ids = %+v", ops.gotCont.EndSessionIDs)
	}
}

func TestTheStatusOfAnErrorFollowsItsKind(t *testing.T) {
	for _, tc := range []struct {
		kind errcode.Kind
		want int
	}{
		{errcode.Unauthorized, http.StatusUnauthorized},
		{errcode.TooManyRequests, http.StatusTooManyRequests},
		{errcode.BadGateway, http.StatusBadGateway},
		{errcode.Forbidden, http.StatusForbidden},
	} {
		kind, want := tc.kind, tc.want
		ops := &fakeOps{err: errcode.NewSystem(login.ErrorDomain, errcode.Create, kind)}
		rec := post(ops, "/login", `{"slug":"password","username":"a","password":"b"}`)
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d", kind, rec.Code, want)
		}
		if cookieNamed(rec, authrest.SessionCookieName) != nil {
			t.Errorf("%s: the failed login set the session cookie", kind)
		}
	}
}

func TestStateReadsTheStartCookie(t *testing.T) {
	ops := &fakeOps{err: errcode.NewSystem(login.ErrorDomain, errcode.Read, errcode.NotFound)}
	rec := post(ops, "/login/state", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	ops = &fakeOps{result: login.Result{Step: login.Step{Status: login.StatusSessionLimit, Challenge: "c2", Sessions: []login.SessionSummary{{ID: entity.NewFieldID[entity.LoginSessionKind](uuid.Must(uuid.NewV7()))}}}}}
	rec = post(ops, "/login/state", "", &http.Cookie{Name: authrest.StartCookieName, Value: "v"})
	if rec.Code != http.StatusOK || ops.gotStart != "v" || !strings.Contains(rec.Body.String(), `"sessions"`) {
		t.Errorf("status = %d, start = %q, body = %s", rec.Code, ops.gotStart, rec.Body)
	}
}

func TestLogoutExpiresTheSessionCookie(t *testing.T) {
	ops := &fakeOps{}
	rec := post(ops, "/logout", "", &http.Cookie{Name: authrest.SessionCookieName, Value: "sv"})
	if rec.Code != http.StatusOK || ops.gotSess != "sv" {
		t.Fatalf("status = %d, session = %q", rec.Code, ops.gotSess)
	}
	if c := cookieNamed(rec, authrest.SessionCookieName); c == nil || c.MaxAge >= 0 {
		t.Errorf("the session cookie is not expired: %+v", c)
	}
	if !strings.Contains(rec.Body.String(), `"logout_url":null`) {
		t.Errorf("body = %s", rec.Body)
	}
	ops = &fakeOps{err: errcode.NewSystem(login.ErrorDomain, errcode.SoftDelete, errcode.Unauthorized)}
	rec = post(ops, "/logout", "", &http.Cookie{Name: authrest.SessionCookieName, Value: "revoked"})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("a logout of a revoked session: status = %d", rec.Code)
	}
	if c := cookieNamed(rec, authrest.SessionCookieName); c == nil || c.MaxAge >= 0 {
		t.Errorf("the session cookie is not expired on an error: %+v", c)
	}
}

func TestOptionsAndDiscover(t *testing.T) {
	label := "Email"
	ops := &fakeOps{options: []login.Option{{Slug: "password", Name: "Password", UsernameLabel: &label}, {Slug: "sso", Name: "SSO", Redirect: true}}}
	rec := post(ops, "/login-options", "")
	var got struct {
		Items []struct {
			Slug, Form    string
			UsernameLabel *string `json:"username_label"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Items) != 2 {
		t.Fatalf("body = %s, %v", rec.Body, err)
	}
	if got.Items[0].Form != "credential" || got.Items[1].Form != "redirect" || got.Items[0].UsernameLabel == nil {
		t.Errorf("items = %+v", got.Items)
	}
	slug := "password"
	ops = &fakeOps{slug: &slug}
	rec = post(ops, "/discover", `{"email":"a@example.com"}`)
	if rec.Code != http.StatusOK || ops.gotEmail != "a@example.com" || !strings.Contains(rec.Body.String(), `"slug":"password"`) {
		t.Errorf("status = %d, email = %q, body = %s", rec.Code, ops.gotEmail, rec.Body)
	}
}

func TestContinueReadsTheCodeOfASecondFactorStep(t *testing.T) {
	ops := &fakeOps{result: login.Result{Step: login.Step{Status: login.StatusAuthenticated}, Session: &login.Cookie{Value: "s"}}}
	rec := post(ops, "/login/continue", `{"challenge":"c1","code":"123456"}`, &http.Cookie{Name: authrest.StartCookieName, Value: "start-value"})
	if rec.Code != http.StatusOK || ops.gotCont.Code == nil || *ops.gotCont.Code != "123456" {
		t.Fatalf("status = %d, input = %+v: %s", rec.Code, ops.gotCont, rec.Body)
	}
}

func TestASetupStepCarriesTheKeyToEnroll(t *testing.T) {
	expires := time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC)
	ops := &fakeOps{result: login.Result{
		Step: login.Step{
			Status: login.StatusSecondFactorSetup, Challenge: "c1", ExpiresAt: &expires,
			TOTP: &login.TOTPEnrollment{Secret: "KEY", URI: "otpauth://totp/x?secret=KEY"},
		},
		Start: &login.Cookie{Value: "start-value", Expires: expires},
	}}
	rec := post(ops, "/login", `{"slug":"password","username":"alice","password":"secret"}`)
	var step struct {
		Status string `json:"status"`
		Totp   *struct {
			Secret string `json:"secret"`
			URI    string `json:"uri"`
		} `json:"totp"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &step); err != nil || step.Status != "second_factor_setup_required" || step.Totp == nil || step.Totp.Secret != "KEY" || step.Totp.URI == "" {
		t.Fatalf("body = %s, %v", rec.Body, err)
	}
}

func TestTheTOTPRoutesCallTheOpsOfTheActingUser(t *testing.T) {
	ops := &fakeOps{enroll: login.TOTPEnrollment{Secret: "KEY", URI: "otpauth://totp/x?secret=KEY"}}
	rec := post(ops, "/totp/enroll", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"secret":"KEY"`) {
		t.Fatalf("enroll: status = %d: %s", rec.Code, rec.Body)
	}
	if ops.gotPassword != nil {
		t.Errorf("an enroll with no body sent the password %q", *ops.gotPassword)
	}
	if rec = post(ops, "/totp/enroll", `{"password":"secret"}`); rec.Code != http.StatusOK || ops.gotPassword == nil || *ops.gotPassword != "secret" {
		t.Fatalf("enroll with a password: status = %d, password = %v: %s", rec.Code, ops.gotPassword, rec.Body)
	}
	if rec = post(ops, "/totp/enroll", `{"password":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an empty password: status = %d", rec.Code)
	}
	rec = post(ops, "/totp/activate", `{"code":"123456"}`)
	if rec.Code != http.StatusOK || ops.gotCode != "123456" || !strings.Contains(rec.Body.String(), `"activated":true`) {
		t.Fatalf("activate: status = %d, code = %q: %s", rec.Code, ops.gotCode, rec.Body)
	}
	rec = post(ops, "/totp/disable", `{"code":"654321"}`)
	if rec.Code != http.StatusOK || ops.gotCode != "654321" || !strings.Contains(rec.Body.String(), `"activated":false`) {
		t.Fatalf("disable: status = %d, code = %q: %s", rec.Code, ops.gotCode, rec.Body)
	}
	if rec = post(ops, "/totp/activate", `{"code":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an empty code: status = %d", rec.Code)
	}
	ops = &fakeOps{err: errcode.NewSystem(login.ErrorDomain, errcode.Update, errcode.Conflict)}
	if rec = post(ops, "/totp/activate", `{"code":"123456"}`); rec.Code != http.StatusConflict {
		t.Errorf("a refused activation: status = %d", rec.Code)
	}
}

func TestALinkStepAnswersTheExternalAccount(t *testing.T) {
	name := "alice"
	ops := &fakeOps{result: login.Result{Step: login.Step{Status: login.StatusLinkRequired, Challenge: "c1", Link: &login.Link{Issuer: "https://idp.example", AccountName: &name}}}}
	rec := post(ops, "/login/continue", `{"challenge":"c0","confirm_link":true}`, &http.Cookie{Name: authrest.StartCookieName, Value: "s"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if ops.gotCont.ConfirmLink == nil || !*ops.gotCont.ConfirmLink {
		t.Errorf("confirm_link = %v", ops.gotCont.ConfirmLink)
	}
	var step struct {
		Link struct {
			Issuer      string  `json:"issuer"`
			AccountName *string `json:"account_name"`
		} `json:"link"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &step); err != nil || step.Link.Issuer != "https://idp.example" || step.Link.AccountName == nil || *step.Link.AccountName != "alice" {
		t.Errorf("body = %s, %v", rec.Body, err)
	}
}

func TestALoginWithAChallengeGivesTheOperationTheStartCookie(t *testing.T) {
	ops := &fakeOps{result: login.Result{Step: login.Step{Status: login.StatusLinkRequired, Challenge: "c2"}}}
	rec := post(ops, "/login", `{"slug":"password","username":"bob","password":"secret","challenge":"c1"}`, &http.Cookie{Name: authrest.StartCookieName, Value: "start-value"})
	if rec.Code != http.StatusOK || ops.gotInput.Challenge != "c1" || ops.gotInput.Start != "start-value" {
		t.Errorf("status = %d, input = %+v", rec.Code, ops.gotInput)
	}
}
