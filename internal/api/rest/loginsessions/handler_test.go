package loginsessionsrest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/loginsessionapi"
	"github.com/lablup/backend.ai/internal/api/rest/loginsessions/gen"
	usersrest "github.com/lablup/backend.ai/internal/api/rest/users"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/domain/user"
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

type unblockUsers struct {
	id  entity.UserID
	err error
}

func (u *unblockUsers) UnblockLogin(_ context.Context, id entity.UserID) (user.User, error) {
	u.id = id
	return user.User{ID: id, Username: "name"}, u.err
}

type jsonRenderer struct{}

func (jsonRenderer) UserJSON(_ context.Context, u user.User) ([]byte, error) {
	return json.Marshal(map[string]any{"id": u.ID.UUID(), "username": u.Username})
}

func TestUnblockUserLoginAnswersTheUserOfTheStore(t *testing.T) {
	users := &unblockUsers{}
	id := uuid.Must(uuid.NewV7())
	res, err := (&Handler{ops: &captureOps{}, users: users, renderer: jsonRenderer{}}).UnblockUserLogin(t.Context(), gen.UnblockUserLoginRequestObject{UserId: id})
	if err != nil {
		t.Fatal(err)
	}
	if users.id.UUID() != id {
		t.Fatalf("UnblockLogin got %v, want %v", users.id, id)
	}
	rec := httptest.NewRecorder()
	if err := res.VisitUnblockUserLoginResponse(rec); err != nil {
		t.Fatal(err)
	}
	var got gen.User
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Id != id || got.Username != "name" {
		t.Fatalf("payload = %s, %v", rec.Body.String(), err)
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, content type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

type userOps struct{ userapi.Ops }

func (userOps) ResourceGroupAssignmentLists(context.Context, []entity.UserID) (query.Partial[entity.UserID, resourcegroup.UserAssignmentList], error) {
	return query.Partial[entity.UserID, resourcegroup.UserAssignmentList]{}, nil
}

type noStorage struct{}

func (noStorage) UserAssignmentLists(context.Context, []entity.UserID) (query.Partial[entity.UserID, storagegroup.UserAssignmentList], error) {
	return query.Partial[entity.UserID, storagegroup.UserAssignmentList]{}, nil
}

func TestUnblockUserLoginRendersWithTheRendererOfTheUsersTag(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	renderer := usersrest.NewRenderer(usersrest.Stores{Ops: userOps{}, Storage: noStorage{}})
	h := &Handler{ops: &captureOps{}, users: &unblockUsers{}, renderer: renderer}
	res, err := h.UnblockUserLogin(t.Context(), gen.UnblockUserLoginRequestObject{UserId: id})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := res.VisitUnblockUserLoginResponse(rec); err != nil {
		t.Fatal(err)
	}
	var got gen.User
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %s: %v", rec.Body.String(), err)
	}
	if got.Id != id || got.Username != "name" || got.ResourceGroupAssignments == nil {
		t.Fatalf("payload = %+v", got)
	}
}

func TestUnblockUserLoginKeepsTheErrorOfTheStore(t *testing.T) {
	users := &unblockUsers{err: errcode.NewEntity(user.Type(), errcode.Update, errcode.Forbidden)}
	_, err := (&Handler{ops: &captureOps{}, users: users, renderer: jsonRenderer{}}).UnblockUserLogin(t.Context(), gen.UnblockUserLoginRequestObject{})
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("UnblockUserLogin = %v, want Forbidden", err)
	}
}

type failRenderer struct{ err error }

func (f failRenderer) UserJSON(context.Context, user.User) ([]byte, error) { return nil, f.err }

func TestUnblockUserLoginKeepsTheErrorOfTheRenderer(t *testing.T) {
	want := errcode.NewEntity(user.Type(), errcode.Update, errcode.Internal)
	h := &Handler{ops: &captureOps{}, users: &unblockUsers{}, renderer: failRenderer{err: want}}
	if _, err := h.UnblockUserLogin(t.Context(), gen.UnblockUserLoginRequestObject{}); !errors.Is(err, want) {
		t.Fatalf("UnblockUserLogin = %v, want %v", err, want)
	}
}
