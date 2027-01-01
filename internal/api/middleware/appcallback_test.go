package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// callbackStore takes every code and keeps the actor of the exchange.
type callbackStore struct {
	middleware.AppAccessStore
	actor *requestctx.Actor
}

func (callbackStore) LookupAppFrontend(context.Context, ingressfrontend.TokenHash, ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error) {
	return ingressfrontend.AppFrontend{}, true, nil
}

func (callbackStore) LookupAppCode(context.Context, []byte) (entity.LoginSessionID, bool, error) {
	return entity.LoginSessionID{}, true, nil
}

func (s callbackStore) ExchangeAppCode(ctx context.Context, _ ingressfrontend.CodeExchange) (string, error) {
	*s.actor, _ = requestctx.ActorFrom(ctx)
	return "/", nil
}

// validSessions has one valid login session for every id.
type validSessions struct{ middleware.AppLoginSessions }

func (validSessions) LookupSessionByID(context.Context, entity.LoginSessionID) (login.SessionCredential, bool, error) {
	now := time.Now()
	return login.SessionCredential{
		Active: true, UserActive: true, UserReady: true, UserEmailVerified: true,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}, true, nil
}

type userRoles struct{}

func (userRoles) SystemRole(string) (rbac.SystemRole, error) { return rbac.User, nil }

func TestExtAuthzCallbackActsWithTheLoginSessionMethod(t *testing.T) {
	var actor requestctx.Actor
	secret := strings.Repeat("ab", login.SecretBytes)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		gatewayauth.AuthPath+ingressfrontend.CallbackPath+"?code="+secret+"&state="+secret, nil)
	req.Host = "a.example.com"
	req.Header.Set(gatewayauth.TokenHeader, "component-token")
	req.AddCookie(&http.Cookie{Name: ingressfrontend.StateCookieName, Value: secret})
	rec := httptest.NewRecorder()
	middleware.NewExtAuthz(middleware.ExtAuthzDeps{
		Store: callbackStore{actor: &actor}, Sessions: validSessions{}, Roles: userRoles{},
		Now: time.Now, SessionIdleLimit: time.Hour,
	}).ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d %s, want 302", rec.Code, rec.Body)
	}
	if actor.Kind != requestctx.ActorKindUser || actor.Method != requestctx.AuthMethodLoginSession {
		t.Errorf("actor = %+v, want a user of the login session method", actor)
	}
}
