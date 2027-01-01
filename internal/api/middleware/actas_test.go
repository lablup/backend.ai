package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

type fakeActAsUsers struct {
	facts   map[entity.UserID]login.Facts
	readErr error
	roleErr error
	reads   int
}

func (f *fakeActAsUsers) UserByID(_ context.Context, id entity.UserID) (login.Facts, bool, error) {
	f.reads++
	facts, ok := f.facts[id]
	return facts, ok, f.readErr
}

func (f *fakeActAsUsers) SystemRole(role string) (rbac.SystemRole, error) {
	if role == "superadmin" {
		return rbac.Superadmin, f.roleErr
	}
	return rbac.User, f.roleErr
}

func actAsUser() requestctx.ActorUser {
	return requestctx.ActorUser{
		ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin,
		DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())),
	}
}

func TestActAs(t *testing.T) {
	admin := actAsUser()
	plain := admin
	plain.Role = rbac.User
	monitor := admin
	monitor.Role = rbac.Monitor
	target := actAsUser()
	target.Role = rbac.User
	blocked := actAsUser()
	facts := login.Facts{ID: target.ID, DomainID: target.DomainID, Role: "user", Active: true, Ready: true, EmailVerified: true}
	inactive := facts
	inactive.ID, inactive.Active = blocked.ID, false
	limited := actAsUser()
	noLogins := facts
	noLogins.ID, noLogins.MaxConcurrentLogins = limited.ID, new(int32(0))
	id := target.ID.UUID().String()
	unknown := uuid.Must(uuid.NewV7()).String()
	broken := errors.New("broken")

	for _, c := range []struct {
		name      string
		requester requestctx.ActorUser
		// method is the login session when nil.
		method  *requestctx.AuthMethod
		header  []string
		readErr error
		roleErr error
		noPort  bool
		status  int
		reads   int
	}{
		{name: "no header", requester: plain, method: new(requestctx.AuthMethodPersonalToken), status: http.StatusOK},
		{name: "no header and no port", requester: admin, noPort: true, status: http.StatusOK},
		{name: "acts", requester: admin, header: []string{id}, status: http.StatusOK, reads: 1},
		{name: "no port", requester: admin, header: []string{id}, noPort: true, status: http.StatusForbidden},
		{name: "personal token", requester: admin, method: new(requestctx.AuthMethodPersonalToken), header: []string{id}, status: http.StatusForbidden},
		{name: "cli token", requester: admin, method: new(requestctx.AuthMethodCLIToken), header: []string{id}, status: http.StatusForbidden},
		{name: "unknown method", requester: admin, method: new(requestctx.AuthMethodUnknown), header: []string{id}, status: http.StatusForbidden},
		{name: "user", requester: plain, header: []string{id}, status: http.StatusForbidden},
		{name: "monitor", requester: monitor, header: []string{id}, status: http.StatusForbidden},
		{name: "user with a bad value", requester: plain, header: []string{"x"}, status: http.StatusForbidden},
		{name: "token with a bad value", requester: admin, method: new(requestctx.AuthMethodPersonalToken), header: []string{"x"}, status: http.StatusForbidden},
		{name: "empty", requester: admin, header: []string{""}, status: http.StatusBadRequest},
		{name: "not a UUID", requester: admin, header: []string{"alice"}, status: http.StatusBadRequest},
		{name: "36 characters", requester: admin, header: []string{"zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"}, status: http.StatusBadRequest},
		{name: "urn", requester: admin, header: []string{"urn:uuid:" + id}, status: http.StatusBadRequest},
		{name: "braces", requester: admin, header: []string{"{" + id + "}"}, status: http.StatusBadRequest},
		{name: "two values", requester: admin, header: []string{id, id}, status: http.StatusBadRequest},
		{name: "no such user", requester: admin, header: []string{unknown}, status: http.StatusNotFound, reads: 1},
		{name: "may not log in", requester: admin, header: []string{blocked.ID.UUID().String()}, status: http.StatusForbidden, reads: 1},
		{name: "no logins allowed", requester: admin, header: []string{limited.ID.UUID().String()}, status: http.StatusForbidden, reads: 1},
		{name: "read fails", requester: admin, header: []string{id}, readErr: broken, status: http.StatusInternalServerError, reads: 1},
		{name: "role fails", requester: admin, header: []string{id}, roleErr: broken, status: http.StatusInternalServerError, reads: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			users := &fakeActAsUsers{facts: map[entity.UserID]login.Facts{target.ID: facts, blocked.ID: inactive, limited.ID: noLogins}, readErr: c.readErr, roleErr: c.roleErr}
			var port middleware.ActAsUsers = users
			if c.noPort {
				port = nil
			}
			actor := requestctx.UserActor(c.requester, c.requester)
			actor.Method = requestctx.AuthMethodLoginSession
			if c.method != nil {
				actor.Method = *c.method
			}
			var got requestctx.Actor
			served := false
			h := middleware.ActAs(port)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				served = true
				got, _ = requestctx.ActorFrom(r.Context())
			}))
			req := httptest.NewRequestWithContext(requestctx.WithActor(t.Context(), actor), http.MethodGet, "/api/v2/x", nil)
			for _, v := range c.header {
				req.Header.Add(middleware.ActAsHeader, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.status || served != (c.status == http.StatusOK) || users.reads != c.reads {
				t.Fatalf("status = %d, served = %v, reads = %d; want %d and %d reads", rec.Code, served, users.reads, c.status, c.reads)
			}
			if !served {
				return
			}
			want := actor
			if len(c.header) > 0 {
				want.ActedAs = target
			}
			if got != want {
				t.Errorf("actor = %+v, want %+v", got, want)
			}
		})
	}
}

// A request with no actor, on a path served without authentication, passes on with none.
func TestActAsPassesARequestWithNoActor(t *testing.T) {
	served := false
	h := middleware.ActAs(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, has := requestctx.ActorFrom(r.Context())
		served = !has
	}))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v2/x", nil)
	req.Header.Set(middleware.ActAsHeader, uuid.Must(uuid.NewV7()).String())
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !served {
		t.Error("the request is not served without an actor")
	}
}

// The login check of the apps runs as the user of the session cookie, so it refuses the header
// before it reads anything.
func TestAppLoginRefusesActAs(t *testing.T) {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v2/auth/app-login", nil)
	req.Header.Set(middleware.ActAsHeader, uuid.Must(uuid.NewV7()).String())
	rec := httptest.NewRecorder()
	middleware.NewAppLogin(middleware.AppLoginDeps{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || rec.Header().Get("Location") != "" {
		t.Errorf("status = %d, location = %q", rec.Code, rec.Header().Get("Location"))
	}
}
