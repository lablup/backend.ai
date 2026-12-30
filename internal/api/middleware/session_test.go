package middleware_test

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

const sessionCookie = "bai_session"

type fakeSessions struct {
	rows    map[string]login.SessionCredential
	touched []entity.LoginSessionID
}

func (f *fakeSessions) LookupSession(_ context.Context, hash []byte) (login.SessionCredential, bool, error) {
	c, ok := f.rows[string(hash)]
	return c, ok, nil
}

func (f *fakeSessions) SystemRole(string) (rbac.SystemRole, error) { return rbac.User, nil }

func (f *fakeSessions) TouchSession(_ context.Context, id entity.LoginSessionID, _ time.Time, _ time.Duration) error {
	f.touched = append(f.touched, id)
	return nil
}

const idleLimit = 7 * 24 * time.Hour

func sessionNow() time.Time { return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) }

// addSession stores a valid session and returns the text of its cookie.
func (f *fakeSessions) addSession(t *testing.T, mod func(*login.SessionCredential)) string {
	t.Helper()
	s, err := login.NewSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := login.SessionCredential{
		ID: entity.NewFieldID[entity.LoginSessionKind](uuid.Must(uuid.NewV7())), UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		Active: true, UserActive: true, UserReady: true, UserEmailVerified: true, ExpiresAt: sessionNow().Add(time.Hour), UserRole: "user", CreatedAt: sessionNow().Add(-time.Minute),
	}
	if mod != nil {
		mod(&c)
	}
	if f.rows == nil {
		f.rows = map[string]login.SessionCredential{}
	}
	f.rows[string(s.Hash)] = c
	return s.Value
}

func sessionKind(t *testing.T, store *fakeSessions, value string) (kind errcode.Kind) {
	t.Helper()
	a := middleware.NewSessionAuthenticator(store, sessionCookie, sessionNow, idleLimit)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if value != "" {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: value})
	}
	_, err := a.Authenticate(r)
	if err == nil {
		return ""
	}
	k, _ := errcode.KindOf(err)
	return k
}

func TestAValidSessionCookieAuthenticatesAndRecordsTheAccess(t *testing.T) {
	store := &fakeSessions{}
	value := store.addSession(t, func(c *login.SessionCredential) { c.CreatedAt = sessionNow().Add(-idleLimit/2 - time.Hour) })
	if k := sessionKind(t, store, value); k != "" {
		t.Fatalf("kind = %q, want none", k)
	}
	if len(store.touched) != 1 {
		t.Errorf("touched = %d, want 1 once half of the idle limit has passed", len(store.touched))
	}
	recent := sessionNow().Add(-time.Hour)
	fresh := store.addSession(t, func(c *login.SessionCredential) { c.LastAccessedAt = &recent })
	store.touched = nil
	if k := sessionKind(t, store, fresh); k != "" || len(store.touched) != 0 {
		t.Errorf("an access within half of the idle limit was recorded again: kind %q, touched %d", k, len(store.touched))
	}
}

func TestASessionThatIsExpiredRevokedOrOfAnInactiveUserIsRejected(t *testing.T) {
	store := &fakeSessions{}
	for name, mod := range map[string]func(*login.SessionCredential){
		"expired":          func(c *login.SessionCredential) { c.ExpiresAt = sessionNow() },
		"revoked":          func(c *login.SessionCredential) { c.Active = false },
		"inactive user":    func(c *login.SessionCredential) { c.UserActive = false },
		"unverified email": func(c *login.SessionCredential) { c.UserEmailVerified = false },
		"not ready":        func(c *login.SessionCredential) { c.UserReady = false },
		"unused":           func(c *login.SessionCredential) { last := sessionNow().Add(-idleLimit); c.LastAccessedAt = &last },
		"never used":       func(c *login.SessionCredential) { c.CreatedAt = sessionNow().Add(-idleLimit) },
	} {
		if k := sessionKind(t, store, store.addSession(t, mod)); k != errcode.Unauthorized {
			t.Errorf("%s: kind = %q, want unauthorized", name, k)
		}
	}
	unsaved, err := login.NewSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"no cookie": "", "not a secret": "abc", "unknown": unsaved.Value} {
		if k := sessionKind(t, store, value); k != errcode.Unauthorized {
			t.Errorf("%s: kind = %q, want unauthorized", name, k)
		}
	}
}

func TestTheBearerHeaderPicksTheBearerAuthenticator(t *testing.T) {
	store := &fakeSessions{}
	value := store.addSession(t, nil)
	session := middleware.NewSessionAuthenticator(store, sessionCookie, sessionNow, idleLimit)
	either := middleware.EitherAuthenticator{Bearer: rejecting{}, Session: session}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: value})
	if _, err := either.Authenticate(r); err != nil {
		t.Fatalf("a cookie request: %v", err)
	}
	r.Header.Set("Authorization", "Bearer x")
	if _, err := either.Authenticate(r); err == nil {
		t.Fatal("a request with an Authorization header used the cookie")
	}
}

func TestOriginCheck(t *testing.T) {
	reached := false
	trusted, err := middleware.TrustedOrigins([]string{"https://webui.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	h := middleware.OriginCheck(func(r *http.Request) bool { return r.URL.Path == "/callback" }, trusted)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}))
	for _, tc := range []struct {
		name, method, path, origin, fetchSite string
		cookie, bearer                        bool
		want                                  int
	}{
		{"same origin write", http.MethodPost, "/x", "http://example.com", "", true, false, http.StatusOK},
		{"other origin write", http.MethodPost, "/x", "http://evil.example", "", true, false, http.StatusForbidden},
		{"cross-site fetch metadata", http.MethodPost, "/x", "", "cross-site", true, false, http.StatusForbidden},
		{"other origin read", http.MethodGet, "/x", "http://evil.example", "", true, false, http.StatusOK},
		{"other origin write with bearer", http.MethodPost, "/x", "http://evil.example", "", true, true, http.StatusOK},
		{"other origin write without cookie (login CSRF)", http.MethodPost, "/x", "http://evil.example", "", false, false, http.StatusForbidden},
		{"trusted origin write", http.MethodPost, "/x", "https://webui.example.com", "", false, false, http.StatusOK},
		{"callback", http.MethodPost, "/callback", "http://evil.example", "", true, false, http.StatusOK},
		{"not a browser", http.MethodPost, "/x", "", "", true, false, http.StatusOK},
	} {
		reached = false
		r := httptest.NewRequest(tc.method, "http://example.com"+tc.path, nil)
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", tc.fetchSite)
		}
		if tc.cookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "v"})
		}
		if tc.bearer {
			r.Header.Set("Authorization", "Bearer x")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want || reached != (tc.want == http.StatusOK) {
			t.Errorf("%s: status = %d, reached = %v, want %d", tc.name, rec.Code, reached, tc.want)
		}
	}
}

type rejecting struct{}

func (rejecting) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized)
}

func TestACookieWithABearerHeaderIs400(t *testing.T) {
	h := middleware.RejectCookieWithBearer(sessionCookie)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for name, tc := range map[string]struct {
		cookie, bearer bool
		want           int
	}{"both": {true, true, http.StatusBadRequest}, "cookie": {true, false, http.StatusOK}, "bearer": {false, true, http.StatusOK}, "neither": {false, false, http.StatusOK}} {
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		if tc.cookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "v"})
		}
		if tc.bearer {
			r.Header.Set("Authorization", "Bearer x")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", name, rec.Code, tc.want)
		}
	}
}

func TestABodyThatIsNotJSONIsRejected(t *testing.T) {
	h := middleware.RequireJSON(func(r *http.Request) bool { return r.URL.Path == "/form" })(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, tc := range []struct {
		name, path, contentType, body string
		want                          int
	}{
		{"json", "/x", "application/json", "{}", http.StatusOK},
		{"json with charset", "/x", "application/json; charset=utf-8", "{}", http.StatusOK},
		{"text", "/x", "text/plain", "{}", http.StatusBadRequest},
		{"form", "/x", "application/x-www-form-urlencoded", "a=b", http.StatusBadRequest},
		{"no content type", "/x", "", "{}", http.StatusBadRequest},
		{"no body", "/x", "", "", http.StatusOK},
		{"skipped form", "/form", "application/x-www-form-urlencoded", "a=b", http.StatusOK},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		if tc.contentType != "" {
			r.Header.Set("Content-Type", tc.contentType)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", tc.name, rec.Code, tc.want)
		}
	}
}

func TestTrustedOriginsRejectsWhatIsNotAnOrigin(t *testing.T) {
	for _, o := range []string{"*", "https://*.example.com", "https://webui.example.com/app", "https://webui.example.com/", "webui.example.com", "ftp://example.com", "https://u@example.com", "https://example.com?x=1"} {
		if _, err := middleware.TrustedOrigins([]string{o}); err == nil {
			t.Errorf("%q was accepted", o)
		}
	}
	if _, err := middleware.TrustedOrigins([]string{"https://webui.example.com", "http://localhost:8080"}); err != nil {
		t.Errorf("a valid list: %v", err)
	}
}
