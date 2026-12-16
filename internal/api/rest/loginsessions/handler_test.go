package loginsessionsrest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/loginsessionapi"
	"github.com/lablup/backend.ai/internal/api/rest/loginsessions/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type captureOps struct {
	loginsessionapi.Ops
	global  loginsession.SearchInput
	scoped  loginsession.ScopedSearchInput
	revoked entity.LoginSessionID
	user    entity.UserID
}

func (c *captureOps) GlobalSearch(_ context.Context, in loginsession.SearchInput) (query.Result[loginsession.LoginSession], error) {
	c.global = in
	return query.Result[loginsession.LoginSession]{}, nil
}

func (c *captureOps) ScopedSearch(_ context.Context, in loginsession.ScopedSearchInput) (query.Result[loginsession.LoginSession], error) {
	c.scoped = in
	return query.Result[loginsession.LoginSession]{Total: 1, Items: []loginsession.LoginSession{{Status: loginsession.StatusActive, CreatedAt: time.Unix(1, 0)}}}, nil
}

func (c *captureOps) Revoke(_ context.Context, id entity.LoginSessionID) (loginsession.LoginSession, error) {
	c.revoked = id
	return loginsession.LoginSession{ID: id, Status: loginsession.StatusRevoked}, nil
}

func (c *captureOps) RevokeUser(_ context.Context, user entity.UserID) ([]loginsession.LoginSession, error) {
	c.user = user
	return []loginsession.LoginSession{{Status: loginsession.StatusRevoked}}, nil
}

func TestScopedSearchKeepsTheUsersAndTheFilter(t *testing.T) {
	ops := &captureOps{}
	user := uuid.Must(uuid.NewV7())
	revoked := gen.LoginSessionStatus("revoked")
	res, err := (&Handler{ops: ops}).ScopedSearchLoginSessions(t.Context(), gen.ScopedSearchLoginSessionsRequestObject{Body: &gen.ScopedSearchLoginSessionsInput{
		Scope:  gen.LoginSessionScope{UserIds: []uuid.UUID{user}},
		Filter: &gen.ScopedLoginSessionFilter{Status: &gen.LoginSessionStatusEnumFilter{Equals: &revoked}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.scoped.UserIDs) != 1 || ops.scoped.UserIDs[0].UUID() != user {
		t.Fatalf("users = %+v, want the user of the scope", ops.scoped.UserIDs)
	}
	if s := ops.scoped.Filter.Status; s == nil || s.Equals == nil || *s.Equals != loginsession.StatusRevoked {
		t.Fatalf("status filter = %+v, want revoked", s)
	}
	if got := res.(gen.ScopedSearchLoginSessions200JSONResponse); got.TotalCount != 1 || len(got.Items) != 1 {
		t.Fatalf("page = %+v", got)
	}
}

func TestAdminSearchTakesNoBody(t *testing.T) {
	if _, err := (&Handler{ops: &captureOps{}}).AdminSearchLoginSessions(t.Context(), gen.AdminSearchLoginSessionsRequestObject{}); err != nil {
		t.Fatal(err)
	}
}

func TestRevokeKeepsTheSessionAndAnswersItsStatus(t *testing.T) {
	ops := &captureOps{}
	id := uuid.Must(uuid.NewV7())
	res, err := (&Handler{ops: ops}).RevokeLoginSession(t.Context(), gen.RevokeLoginSessionRequestObject{LoginSessionId: id})
	if err != nil {
		t.Fatal(err)
	}
	if ops.revoked.UUID() != id {
		t.Fatalf("Revoke got %v, want %v", ops.revoked, id)
	}
	if got := res.(gen.RevokeLoginSession200JSONResponse); got.Status != gen.LoginSessionStatus("revoked") {
		t.Fatalf("status = %q, want revoked", got.Status)
	}
}

func TestRevokeUserSessionsListsTheRevokedOnes(t *testing.T) {
	ops := &captureOps{}
	user := uuid.Must(uuid.NewV7())
	res, err := (&Handler{ops: ops}).RevokeUserLoginSessions(t.Context(), gen.RevokeUserLoginSessionsRequestObject{UserId: user})
	if err != nil {
		t.Fatal(err)
	}
	if ops.user.UUID() != user {
		t.Fatalf("RevokeUser got %v, want %v", ops.user, user)
	}
	if got := res.(gen.RevokeUserLoginSessions200JSONResponse); len(got.RevokedSessions) != 1 {
		t.Fatalf("payload = %+v", got)
	}
}

func TestUnblockUserLoginIsNotImplemented(t *testing.T) {
	_, err := (&Handler{ops: &captureOps{}}).UnblockUserLogin(t.Context(), gen.UnblockUserLoginRequestObject{})
	if kind, _ := errcode.KindOf(err); kind != errcode.NotImplemented {
		t.Fatalf("UnblockUserLogin = %v, want NotImplemented", err)
	}
}
