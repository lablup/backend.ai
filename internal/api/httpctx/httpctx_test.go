package httpctx_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/httpctx"
)

func TestAHandlerReadsACookieAndSetsSeveral(t *testing.T) {
	var got string
	var found bool
	h := httpctx.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		got, found, err = httpctx.Cookie(r.Context(), "start")
		if err != nil {
			t.Error(err)
		}
		if err := httpctx.SetCookie(r.Context(), &http.Cookie{Name: "session", Value: "s1", Path: "/", HttpOnly: true}); err != nil {
			t.Error(err)
		}
		if err := httpctx.SetCookie(r.Context(), &http.Cookie{Name: "start", Path: "/api/v2/auth", MaxAge: -1}); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.AddCookie(&http.Cookie{Name: "start", Value: "abc"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !found || got != "abc" {
		t.Fatalf("cookie = %q, %v, want abc", got, found)
	}
	set := rec.Result().Header.Values("Set-Cookie")
	if len(set) != 2 || !strings.HasPrefix(set[0], "session=s1") || !strings.Contains(set[1], "start=") || !strings.Contains(set[1], "Max-Age=0") {
		t.Fatalf("Set-Cookie = %q, want the session cookie and the expired start cookie", set)
	}
}

func TestACookieThatIsNotThereIsNotFound(t *testing.T) {
	h := httpctx.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if _, ok, err := httpctx.Cookie(r.Context(), "start"); ok || err != nil {
			t.Errorf("Cookie = %v, %v, want not found", ok, err)
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
}

func TestTheQueryAndTheFormKeepTheParametersTheSchemaDoesNotDeclare(t *testing.T) {
	h := httpctx.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		q, err := httpctx.Query(r.Context())
		if err != nil || q.Get("iss") != "https://idp.example" || q.Get("code") != "c" {
			t.Errorf("Query = %v, %v", q, err)
		}
		f, err := httpctx.PostForm(r.Context())
		if err != nil || f.Get("SAMLart") != "art" || f.Get("iss") != "form-iss" {
			t.Errorf("PostForm = %v, %v", f, err)
		}
	}))
	body := url.Values{"SAMLart": {"art"}, "iss": {"form-iss"}}.Encode()
	req := httptest.NewRequest(http.MethodPost, "/x?code=c&iss=https%3A%2F%2Fidp.example", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(httptest.NewRecorder(), req)
}

func TestACallWithoutTheMiddlewareFails(t *testing.T) {
	ctx := httptest.NewRequest(http.MethodGet, "/x", nil).Context()
	if _, _, err := httpctx.Cookie(ctx, "a"); err == nil {
		t.Error("Cookie without the middleware succeeded")
	}
	if err := httpctx.SetCookie(ctx, &http.Cookie{Name: "a", Value: "b"}); err == nil {
		t.Error("SetCookie without the middleware succeeded")
	}
}
