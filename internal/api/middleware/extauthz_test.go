package middleware_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
)

// panickingStore panics on the first read of the check.
type panickingStore struct{ middleware.AppAccessStore }

func (panickingStore) LookupAppFrontend(context.Context, ingressfrontend.TokenHash, ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error) {
	panic("boom")
}

func TestExtAuthzPanicIsA500WithoutThePath(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, gatewayauth.AuthPath+"/app-secret-path?token=app-secret", nil)
	req.Host = "a.example.com"
	req.Header.Set(gatewayauth.TokenHeader, "component-token")
	rec := httptest.NewRecorder()
	middleware.NewExtAuthz(middleware.ExtAuthzDeps{Store: panickingStore{}, Now: time.Now}).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(logs.String(), "handler panicked") {
		t.Errorf("the panic is not logged: %s", logs.String())
	}
	for _, hidden := range []string{"app-secret", "component-token"} {
		if strings.Contains(logs.String()+rec.Body.String(), hidden) {
			t.Errorf("the log or the response has %q", hidden)
		}
	}
}
