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

type authFunc func(*http.Request) (rbac.Principal, error)

func (f authFunc) Authenticate(r *http.Request) (rbac.Principal, error) { return f(r) }

func TestAuthenticate(t *testing.T) {
	want := rbac.Principal{UserID: entity.NewID[entity.UserKind](uuid.MustParse("0192a1b2-0000-7000-8000-000000000004"))}
	var got rbac.Principal
	var ok bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = rbac.PrincipalFrom(r.Context())
	})

	rec := do(middleware.Authenticate(authFunc(func(*http.Request) (rbac.Principal, error) { return want, nil }))(next), nil)
	if rec.Code != http.StatusOK || !ok || got != want {
		t.Fatalf("status %d, principal %v %v", rec.Code, got, ok)
	}

	ok = false
	rec = do(middleware.Authenticate(authFunc(func(*http.Request) (rbac.Principal, error) { return rbac.Principal{}, errors.New("no token") }))(next), nil)
	if rec.Code != http.StatusUnauthorized || ok {
		t.Fatalf("a failed authentication: status %d, next called %v", rec.Code, ok)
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
