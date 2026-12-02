package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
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
		seen = middleware.RequestIDFrom(r.Context())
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
