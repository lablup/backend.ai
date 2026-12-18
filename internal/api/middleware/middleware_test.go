package middleware_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

func do(h http.Handler, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRequestID(t *testing.T) {
	var seen string
	h := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = requestctx.RequestIDFrom(r.Context())
	}))
	rec := do(h, map[string]string{middleware.RequestIDHeader: "abc"})
	if seen != "abc" || rec.Header().Get(middleware.RequestIDHeader) != "abc" {
		t.Fatalf("a given id: context %q, header %q", seen, rec.Header().Get(middleware.RequestIDHeader))
	}
	rec = do(h, nil)
	if _, err := uuid.Parse(seen); err != nil || rec.Header().Get(middleware.RequestIDHeader) != seen {
		t.Fatalf("a made id: context %q, header %q", seen, rec.Header().Get(middleware.RequestIDHeader))
	}
}

func TestRecover(t *testing.T) {
	h := middleware.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := do(h, nil)
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("the body shows the panic value: %s", rec.Body)
	}
}

// captureLogs makes the default logger write to the returned buffer until the test ends.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &logs
}

func TestRecoverLogsTheValueAndTheStack(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"string", "boom", "panic: boom"},
		{"error", errors.New("kaboom"), "panic: kaboom"},
		{"other value", 42, "panic: 42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			h := middleware.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(tt.value) }))
			rec := do(h, nil)

			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", rec.Code)
			}
			if !strings.Contains(logs.String(), tt.want) {
				t.Errorf("the log lacks %q:\n%s", tt.want, logs)
			}
			if !strings.Contains(logs.String(), "stack=") || !strings.Contains(logs.String(), "middleware_test.go") {
				t.Errorf("the log lacks the stack of the panic:\n%s", logs)
			}
			if body := rec.Body.String(); strings.Contains(body, tt.want[len("panic: "):]) || strings.Contains(body, "goroutine") || strings.Contains(body, ".go:") {
				t.Errorf("the response shows the panic value or the stack: %s", body)
			}
		})
	}
}

func TestLogStatus(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"writes nothing", func(http.ResponseWriter, *http.Request) {}, "status=200"},
		{"writes a body", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }, "status=200"},
		{"sets a status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }, "status=404"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			do(middleware.Log(tt.handler), nil)
			if !strings.Contains(logs.String(), tt.want) {
				t.Errorf("the log lacks %q:\n%s", tt.want, logs)
			}
		})
	}
}

func TestRecoverPassesAbort(t *testing.T) {
	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want http.ErrAbortHandler", v)
		}
	}()
	h := middleware.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	do(h, nil)
}

type authFunc func(*http.Request) (requestctx.ActorUser, error)

func (f authFunc) Authenticate(r *http.Request) (requestctx.ActorUser, error) { return f(r) }

func TestAuthenticate(t *testing.T) {
	want := requestctx.ActorUser{
		ID:       entity.NewID[entity.UserKind](uuid.MustParse("0192a1b2-0000-7000-8000-000000000004")),
		Role:     rbac.User,
		DomainID: entity.NewID[entity.DomainKind](uuid.MustParse("0192a1b2-0000-7000-8000-000000000006")),
	}
	var got requestctx.Actor
	var ok bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = requestctx.ActorFrom(r.Context())
	})

	rec := do(middleware.Authenticate(authFunc(func(*http.Request) (requestctx.ActorUser, error) { return want, nil }))(next), nil)
	if wantActor := requestctx.UserActor(want, want); rec.Code != http.StatusOK || !ok || got != wantActor {
		t.Fatalf("status %d, actor %+v %v, want the user as the requester and the user it runs as", rec.Code, got, ok)
	}

	ok = false
	rec = do(middleware.Authenticate(authFunc(func(*http.Request) (requestctx.ActorUser, error) {
		return requestctx.ActorUser{}, errors.New("no token")
	}))(next), nil)
	if rec.Code != http.StatusUnauthorized || ok {
		t.Fatalf("a failed authentication: status %d, next called %v", rec.Code, ok)
	}
}

type positionsFunc func(context.Context, entity.UserID) (requestctx.WritePositions, error)

func (f positionsFunc) ReadPositions(ctx context.Context, u entity.UserID) (requestctx.WritePositions, error) {
	return f(ctx, u)
}

func TestWritePositions(t *testing.T) {
	user := entity.NewID[entity.UserKind](uuid.MustParse("0192a1b2-0000-7000-8000-000000000005"))
	want := requestctx.WritePositions{User: 10, Permission: 20}
	var asked entity.UserID
	read := positionsFunc(func(_ context.Context, u entity.UserID) (requestctx.WritePositions, error) {
		asked = u
		return want, nil
	})
	var got requestctx.WritePositions
	var ok bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = requestctx.WritePositionsFrom(r.Context())
	})

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req = req.WithContext(withUser(req.Context(), requestctx.ActorUser{ID: user, Role: rbac.User}))
	middleware.WritePositions(read)(next).ServeHTTP(httptest.NewRecorder(), req)
	if !ok || got != want || asked != user {
		t.Errorf("positions %+v %v for user %v, want %+v for %v", got, ok, asked, want, user)
	}

	ok = false
	failing := positionsFunc(func(context.Context, entity.UserID) (requestctx.WritePositions, error) {
		return requestctx.WritePositions{}, errors.New("primary down")
	})
	rec := httptest.NewRecorder()
	middleware.WritePositions(failing)(next).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ok {
		t.Errorf("a failed read: status %d, positions set %v; want the request served with none", rec.Code, ok)
	}

	ok = false
	middleware.WritePositions(read)(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if ok {
		t.Errorf("a request without an acting user got positions")
	}
}

func TestChainOrder(t *testing.T) {
	var order []string
	mark := func(name string) middleware.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := middleware.Chain(mark("a"), mark("b"))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		order = append(order, "handler")
	}))
	do(h, nil)
	if strings.Join(order, ",") != "a,b,handler" {
		t.Fatalf("order = %v", order)
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		name    string
		trusted []netip.Prefix
		remote  string
		xff     string
		want    string
	}{
		{"peer without the header", nil, "192.0.2.7:5000", "", "192.0.2.7"},
		{"first address of the header without trusted proxies", nil, "10.0.0.1:5000", "203.0.113.9, 10.0.0.2", "203.0.113.9"},
		{"unparsable entry is skipped", nil, "192.0.2.7:5000", "garbage, 203.0.113.9", "203.0.113.9"},
		{"mapped IPv4 is unmapped", nil, "[::ffff:192.0.2.7]:5000", "", "192.0.2.7"},
		{"trusted chain gives the first untrusted address", trusted, "10.0.0.1:5000", "203.0.113.9, 10.0.0.2", "203.0.113.9"},
		{"forged header from a direct peer is caught by the peer", trusted, "192.0.2.7:5000", "198.51.100.1", "192.0.2.7"},
		{"only trusted hops gives the first address", trusted, "10.0.0.1:5000", "10.0.0.5", "10.0.0.5"},
		{"no address", nil, "garbage", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got string
			h := middleware.ClientIP(c.trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if ip, ok := requestctx.ClientIPFrom(r.Context()); ok {
					got = ip.String()
				}
			}))
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
			req.RemoteAddr = c.remote
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got != c.want {
				t.Fatalf("client ip = %q, want %q", got, c.want)
			}
		})
	}
}

// withUser returns a context with a user actor that requested and runs as u.
func withUser(ctx context.Context, u requestctx.ActorUser) context.Context {
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestOpenPathsSkipAuthentication(t *testing.T) {
	reached := ""
	var hasActor bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = r.URL.Path
		_, hasActor = requestctx.ActorFrom(r.Context())
	})
	failing := middleware.Authenticate(authFunc(func(*http.Request) (requestctx.ActorUser, error) {
		return requestctx.ActorUser{}, errors.New("no token")
	}))
	h := middleware.Open("POST /api/v2/app-configs/public/get").Except(failing)(next)

	serve := func(method, target string) *httptest.ResponseRecorder {
		reached, hasActor = "", false
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
		return rec
	}
	if rec := serve(http.MethodPost, "/api/v2/app-configs/public/get"); rec.Code != http.StatusOK || reached == "" || hasActor {
		t.Fatalf("an open route: status %d, reached %q, actor %v; want the handler with no actor", rec.Code, reached, hasActor)
	}
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/api/v2/app-configs/public/get"},
		{http.MethodPost, "/api/v2/app-configs/public/get/x"},
		{http.MethodPost, "/v2/app-configs/public/get"},
		{http.MethodPost, "/api/v2/app-configs/my/get"},
		{http.MethodPost, "/api/v2/app-configs/%70ublic/get"},
	} {
		if rec := serve(tc.method, tc.target); rec.Code != http.StatusUnauthorized || reached != "" {
			t.Fatalf("%s %s: status %d, reached %q; want 401 before the handler", tc.method, tc.target, rec.Code, reached)
		}
	}
}

func TestOpenPathsMatchAPathVariable(t *testing.T) {
	var reached string
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { reached = r.URL.Path })
	failing := middleware.Authenticate(authFunc(func(*http.Request) (requestctx.ActorUser, error) {
		return requestctx.ActorUser{}, errors.New("no token")
	}))
	h := middleware.Open(
		"GET /api/v2/auth/redirect/{slug}/callback",
		"POST /api/v2/auth/redirect/{slug}/callback",
	).Except(failing)(next)
	serve := func(method, target string) int {
		reached = ""
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
		return rec.Code
	}
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/api/v2/auth/redirect/oidc/callback"},
		{http.MethodPost, "/api/v2/auth/redirect/my-idp/callback"},
	} {
		if code := serve(tc.method, tc.target); code != http.StatusOK || reached == "" {
			t.Fatalf("%s %s: status %d, reached %q; want the handler", tc.method, tc.target, code, reached)
		}
	}
	for _, tc := range []struct{ name, method, target string }{
		{"another method", http.MethodDelete, "/api/v2/auth/redirect/oidc/callback"},
		{"an empty segment", http.MethodGet, "/api/v2/auth/redirect//callback"},
		{"a segment too few", http.MethodGet, "/api/v2/auth/redirect/callback"},
		{"a segment too many", http.MethodGet, "/api/v2/auth/redirect/oidc/x/callback"},
		{"a trailing segment", http.MethodGet, "/api/v2/auth/redirect/oidc/callback/x"},
		{"another literal segment", http.MethodGet, "/api/v2/auth/redirect/oidc/start"},
		{"an encoded segment", http.MethodGet, "/api/v2/auth/redirect/o%69dc/callback"},
		{"an encoded slash", http.MethodGet, "/api/v2/auth/redirect/a%2Fb/callback"},
	} {
		if code := serve(tc.method, tc.target); code != http.StatusUnauthorized || reached != "" {
			t.Fatalf("%s (%s %s): status %d, reached %q; want 401 before the handler", tc.name, tc.method, tc.target, code, reached)
		}
	}
}
