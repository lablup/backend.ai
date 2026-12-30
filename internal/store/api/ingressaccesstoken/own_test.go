package ingressaccesstokenstore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
)

// member makes a user with the bits of its role on itself and perms on the deployments of the
// project.
func (e *env) member(perms ...rbac.Permission) (entity.UserID, context.Context) {
	user := e.f.User(e.f.Domain())
	e.self(user)
	for _, p := range perms {
		e.f.Grant(user, e.project.Runtime(), entity.DeploymentKind{}.Type(), p)
	}
	return user, sessionstoretest.Actor(user, rbac.User)
}

// self gives the user the bits of the role a user has on itself.
func (e *env) self(user entity.UserID) {
	for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
		e.f.Grant(user, user.Runtime(), entity.UserKind{}.Type(), p)
	}
}

// revoke takes away every permission the user has on the project.
func (e *env) revoke(user entity.UserID) {
	e.f.T.Helper()
	if _, err := e.pool.Exec(e.f.T.Context(), `DELETE FROM role_user_relations u USING roles r
		WHERE r.id = u.role_id AND u.user_id = $1 AND r.scope_type = 'project'`, user.UUID()); err != nil {
		e.f.T.Fatal(err)
	}
}

func (e *env) issueOwn(ctx context.Context, frontend ingressfrontendid.FrontendID) (ingressfrontend.IssuedToken, error) {
	return e.store.IssuePersonalToken(ctx, ingressfrontend.IssueTokenInput{FrontendID: frontend})
}

func TestIssuePersonalToken(t *testing.T) {
	e := newEnv(t)
	user, ctx := e.member(rbac.PermissionUse)
	got, err := e.issueOwn(ctx, e.frontend)
	if err != nil || got.AccessToken.UserID == nil || *got.AccessToken.UserID != user || got.Token == "" {
		t.Fatalf("issue with USE: user = %v, %v", got.AccessToken.UserID, err)
	}
	// The general issue needs the UPDATE; without the READ the answer hides the frontend.
	if _, err := e.issue(ctx, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("general issue with USE = %v", err)
	}
	if got, err := e.issueOwn(e.admin, e.frontend); err != nil || got.AccessToken.UserID == nil || *got.AccessToken.UserID != e.userID {
		t.Errorf("superadmin: %v", err)
	}
	before := e.count(t)
	for name, perms := range map[string][]rbac.Permission{
		"no permission": nil, "read": {rbac.PermissionRead}, "update": {rbac.PermissionUpdate},
		"read and update": {rbac.PermissionRead, rbac.PermissionUpdate},
	} {
		_, other := e.member(perms...)
		if _, err := e.issueOwn(other, e.frontend); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("issue with %s = %v, want forbidden", name, err)
		}
	}
	if _, err := e.issueOwn(e.monitor, e.frontend); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("monitor = %v", err)
	}
	if _, err := e.issueOwn(ctx, e.ofOthers); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("another target = %v", err)
	}
	missing := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	if _, err := e.issueOwn(ctx, missing); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("missing frontend = %v", err)
	}
	// The id of a deployment the user has the USE of is no frontend either.
	var target uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT b.entity_id FROM ingress_backends b
		JOIN ingress_frontends f ON f.ingress_backend_id = b.id WHERE f.id = $1`, e.frontend.UUID()).Scan(&target); err != nil {
		t.Fatal(err)
	}
	if _, err := e.issueOwn(ctx, entity.NewFieldID[ingressfrontendid.Kind](target)); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("deployment as the frontend = %v", err)
	}
	if _, err := e.issueOwn(e.admin, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("missing frontend as superadmin = %v", err)
	}
	acting := requestctx.WithActor(ctx, requestctx.UserActor(
		requestctx.ActorUser{ID: e.userID, Role: rbac.Superadmin}, requestctx.ActorUser{ID: user, Role: rbac.User}))
	if _, err := e.issueOwn(acting, e.frontend); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("acting as the user = %v", err)
	}
	if n := e.count(t); n != before {
		t.Errorf("tokens after the refusals = %d, want %d", n, before)
	}
}

func TestPersonalTokenOfItsUser(t *testing.T) {
	e := newEnv(t)
	user, ctx := e.member(rbac.PermissionUse)
	_, other := e.member(rbac.PermissionUse)
	_, manager := e.member(rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionHardDelete)
	mine, err := e.issueOwn(ctx, e.frontend)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := e.issueOwn(other, e.frontend)
	if err != nil {
		t.Fatal(err)
	}
	id := mine.AccessToken.ID

	if _, err := e.store.GetToken(ctx, id); err != nil {
		t.Errorf("get by its user: %v", err)
	}
	e.revoke(user)
	if _, err := e.store.GetToken(ctx, id); err != nil {
		t.Errorf("get after the revoke: %v", err)
	}
	if _, err := e.issueOwn(ctx, e.frontend); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("issue after the revoke = %v", err)
	}

	if _, err := e.store.GetToken(other, id); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("get by another user of the USE = %v", err)
	}
	if _, err := e.store.PurgeToken(other, id); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("purge by another user of the USE = %v", err)
	}
	if _, err := e.store.GetToken(manager, id); err != nil {
		t.Errorf("get by a user of the READ: %v", err)
	}

	res, err := e.store.SearchOwnTokens(ctx, e.frontend, ingressfrontend.TokenSearchInput{})
	if err != nil || res.Total != 1 || !slices.Equal(ids(res), []ingressfrontendid.AccessTokenID{id}) {
		t.Errorf("own tokens = %v of %d, %v", ids(res), res.Total, err)
	}
	res, err = e.store.SearchOwnTokens(e.admin, e.frontend, ingressfrontend.TokenSearchInput{})
	if err != nil || res.Total != 0 {
		t.Errorf("own tokens of a superadmin with none = %v, %v", ids(res), err)
	}
	// A frontend of another target and a missing one answer the same empty page.
	missing := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	for name, frontend := range map[string]ingressfrontendid.FrontendID{"another": e.ofOthers, "missing": missing} {
		res, err := e.store.SearchOwnTokens(ctx, frontend, ingressfrontend.TokenSearchInput{})
		if err != nil || res.Total != 0 || len(res.Items) != 0 {
			t.Errorf("%s frontend = %v of %d, %v", name, ids(res), res.Total, err)
		}
	}
	if _, err := e.store.SearchTokens(ctx, e.frontend, ingressfrontend.TokenSearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("search of every token without the READ = %v", err)
	}

	if got, err := e.store.PurgeToken(ctx, id); err != nil || got.ID != id {
		t.Fatalf("purge by its user: %v", err)
	}
	if _, err := e.store.PurgeToken(manager, theirs.AccessToken.ID); err != nil {
		t.Errorf("purge by a user of the HARD_DELETE: %v", err)
	}
	entries := strings.Join(e.audit.entries, "\n")
	for _, issued := range []ingressfrontend.IssuedToken{mine, theirs} {
		_, secret, _ := strings.Cut(string(issued.Token), ".")
		if strings.Contains(entries, secret) {
			t.Error("an audit entry holds a token secret")
		}
	}
	if !strings.Contains(entries, "ingress access token "+id.String()+" of deployment ") {
		t.Error("the entry of the purge by its user does not name the target")
	}
}
