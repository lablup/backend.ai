package authrest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
)

const formType = "application/x-www-form-urlencoded"

func serve(ops *fakeOps, req *http.Request) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	authrest.Mount(mux, "/api", ops, validate.New())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestStartRedirectAnswersWhereTheBrowserGoesAndIssuesTheStartCookie(t *testing.T) {
	expires := time.Date(2027, 1, 1, 0, 10, 0, 0, time.UTC)
	ops := &fakeOps{started: login.RedirectStarted{
		Redirect: login.Redirect{URL: "https://idp.example/authorize?state=s"}, Start: login.Cookie{Value: "start-value", Expires: expires},
	}}
	rec := post(ops, "/redirect/oidc/start", `{"redirect_to":"/projects"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if ops.gotRedir != (login.RedirectInput{Slug: "oidc", RedirectTo: "/projects"}) {
		t.Errorf("input = %+v", ops.gotRedir)
	}
	start := cookieNamed(rec, authrest.StartCookieName)
	if start == nil || start.Value != "start-value" || !start.HttpOnly || !start.Secure || start.SameSite != http.SameSiteNoneMode || start.Path != authrest.StartCookiePath {
		t.Errorf("start cookie = %+v", start)
	}
	var body struct {
		RedirectURL *string         `json:"redirect_url"`
		PostForm    json.RawMessage `json:"post_form"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.RedirectURL == nil || *body.RedirectURL != "https://idp.example/authorize?state=s" || string(body.PostForm) != "null" {
		t.Errorf("body = %s, %v", rec.Body, err)
	}
}

func TestStartRedirectAnswersAPostFormForAMethodThatPosts(t *testing.T) {
	ops := &fakeOps{started: login.RedirectStarted{
		Redirect: login.Redirect{PostForm: &login.PostForm{Action: "https://idp.example/sso", Fields: map[string]string{"SAMLRequest": "r"}}}, Start: login.Cookie{Value: "s", Expires: time.Now()},
	}}
	rec := post(ops, "/redirect/saml/start", `{}`)
	var body struct {
		RedirectURL *string `json:"redirect_url"`
		PostForm    *struct {
			Action string            `json:"action"`
			Fields map[string]string `json:"fields"`
		} `json:"post_form"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.RedirectURL != nil || body.PostForm == nil || body.PostForm.Action != "https://idp.example/sso" || body.PostForm.Fields["SAMLRequest"] != "r" {
		t.Errorf("body = %s, %v", rec.Body, err)
	}
}

func TestTheCallbackByGETGivesThePluginTheRawQueryAndTheStartCookie(t *testing.T) {
	ops := &fakeOps{callback: login.CallbackResult{
		Location: "/projects",
		Result:   login.Result{Step: login.Step{Status: login.StatusAuthenticated}, Session: &login.Cookie{Value: "session-value", Expires: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)}},
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/redirect/oidc/callback?code=c&state=s&iss=https%3A%2F%2Fidp.example&session_state=x", nil)
	req.AddCookie(&http.Cookie{Name: authrest.StartCookieName, Value: "start-value"})
	rec := serve(ops, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/projects" {
		t.Fatalf("status = %d, location %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	got := ops.gotCall
	if got.Slug != "oidc" || got.Method != http.MethodGet || got.Start != "start-value" || got.Query.Get("iss") != "https://idp.example" || got.Query.Get("session_state") != "x" || got.Query.Get("state") != "s" {
		t.Errorf("input = %+v", got)
	}
	if session := cookieNamed(rec, authrest.SessionCookieName); session == nil || session.Value != "session-value" {
		t.Errorf("session cookie = %+v", session)
	}
	if start := cookieNamed(rec, authrest.StartCookieName); start == nil || start.MaxAge >= 0 {
		t.Errorf("the start cookie is not expired: %+v", start)
	}
}

func TestTheCallbackByPOSTGivesThePluginTheRawForm(t *testing.T) {
	ops := &fakeOps{callback: login.CallbackResult{Location: "/", Result: login.Result{Step: login.Step{Status: login.StatusSessionLimit}}}}
	body := url.Values{"code": {"c"}, "state": {"s"}, "SAMLart": {"a"}}.Encode()
	req := httptest.NewRequest(http.MethodPost, "/api/v2/auth/redirect/saml/callback", strings.NewReader(body))
	req.Header.Set("Content-Type", formType)
	rec := serve(ops, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if ops.gotCall.Method != http.MethodPost || ops.gotCall.Form.Get("SAMLart") != "a" || ops.gotCall.Start != "" {
		t.Errorf("input = %+v", ops.gotCall)
	}
	if cookieNamed(rec, authrest.SessionCookieName) != nil || cookieNamed(rec, authrest.StartCookieName) != nil {
		t.Error("a callback that leaves steps changed a cookie")
	}
}

func TestTheStatusOfACallbackErrorFollowsItsKind(t *testing.T) {
	for kind, want := range map[errcode.Kind]int{
		errcode.InvalidInput: http.StatusBadRequest, errcode.Unauthorized: http.StatusUnauthorized, errcode.Forbidden: http.StatusForbidden,
		errcode.NotFound: http.StatusNotFound, errcode.TooManyRequests: http.StatusTooManyRequests, errcode.BadGateway: http.StatusBadGateway,
		errcode.Conflict: http.StatusConflict, errcode.NotImplemented: http.StatusNotImplemented, errcode.Unavailable: http.StatusServiceUnavailable, errcode.Internal: http.StatusInternalServerError,
	} {
		ops := &fakeOps{err: errcode.NewSystem(login.ErrorDomain, errcode.Read, kind)}
		rec := serve(ops, httptest.NewRequest(http.MethodGet, "/api/v2/auth/redirect/oidc/callback?state=s", nil))
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d", kind, rec.Code, want)
		}
	}
}

func TestTheBackchannelLogoutGivesThePluginTheWholeForm(t *testing.T) {
	ops := &fakeOps{}
	body := url.Values{"logout_token": {"t"}, "extra": {"x"}}.Encode()
	req := httptest.NewRequest(http.MethodPost, "/api/v2/auth/redirect/oidc/backchannel-logout", strings.NewReader(body))
	req.Header.Set("Content-Type", formType)
	rec := serve(ops, req)
	if rec.Code != http.StatusOK || ops.gotSlug != "oidc" || ops.gotBackFrm.Get("logout_token") != "t" || ops.gotBackFrm.Get("extra") != "x" {
		t.Errorf("status = %d, slug %q, form %v", rec.Code, ops.gotSlug, ops.gotBackFrm)
	}
	ops = &fakeOps{err: errcode.NewSystem(login.ErrorDomain, errcode.SoftDelete, errcode.InvalidInput)}
	req = httptest.NewRequest(http.MethodPost, "/api/v2/auth/redirect/oidc/backchannel-logout", strings.NewReader(body))
	req.Header.Set("Content-Type", formType)
	if rec := serve(ops, req); rec.Code != http.StatusBadRequest {
		t.Errorf("a logout token that does not verify is %d, want 400", rec.Code)
	}
}

func TestABodyOverTheLimitIsRefused(t *testing.T) {
	ops := &fakeOps{}
	body := "logout_token=" + strings.Repeat("a", 70<<10)
	req := httptest.NewRequest(http.MethodPost, "/api/v2/auth/redirect/oidc/backchannel-logout", strings.NewReader(body))
	req.Header.Set("Content-Type", formType)
	rec := serve(ops, req)
	if rec.Code < 400 || rec.Code >= 500 || ops.gotSlug != "" {
		t.Errorf("status = %d, slug %q: a body over 64 KB reached the operation", rec.Code, ops.gotSlug)
	}
}
