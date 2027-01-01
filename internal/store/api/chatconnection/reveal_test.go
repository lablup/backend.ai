package chatconnectionstore_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	chatconnectionstore "github.com/lablup/backend.ai/internal/store/api/chatconnection"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// withMethod is ctx with the authentication method of its actor.
func withMethod(ctx context.Context, m requestctx.AuthMethod) context.Context {
	a, _ := requestctx.ActorFrom(ctx)
	a.Method = m
	return requestctx.WithActor(ctx, a)
}

func sessionCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	return withMethod(actorCtx(id, role), requestctx.AuthMethodLoginSession)
}

// lastEntry is the audit entry of the last operation, which holds neither the key nor the
// stored value.
func lastEntry(t *testing.T, e *env) audit.Entry {
	t.Helper()
	if text := e.audit.text(); strings.Contains(text, plainKey) || strings.Contains(text, "bai-enc:") {
		t.Errorf("the audit holds the key: %s", text)
	}
	return e.audit.entries[len(e.audit.entries)-1]
}

func TestTheOwnerRevealsTheKeyWithALoginSession(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-reveal-owner")
	ctx := sessionCtx(u, rbac.User)
	with, err := e.store.Create(ctx, create("with"))
	if err != nil {
		t.Fatal(err)
	}
	in := create("without")
	in.APIKey = nil
	without, err := e.store.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	key, err := e.store.RevealAPIKey(ctx, with.ID)
	if err != nil || key == nil || string(*key) != plainKey {
		t.Fatalf("RevealAPIKey = %v, %v", key, err)
	}
	entry := lastEntry(t, e)
	if entry.Result != audit.Succeeded || entry.Operation.ActionName != "reveal_chat_connection_api_key" || entry.Requester != u || entry.ActedAs != u ||
		!slices.Equal(entry.Targets, []entity.RuntimeID{u.Runtime()}) || !strings.Contains(entry.Description, with.ID.String()) {
		t.Errorf("audit entry = %+v", entry)
	}
	key, err = e.store.RevealAPIKey(ctx, without.ID)
	if err != nil || key != nil || lastEntry(t, e).Result != audit.Succeeded {
		t.Errorf("RevealAPIKey with no stored key = %v, %v", key, err)
	}
}

// wantRefused reveals id and expects no key, Forbidden and the audit entry of a refusal.
func wantRefused(t *testing.T, e *env, ctx context.Context, id chatconnection.ID) string {
	t.Helper()
	before := len(e.audit.entries)
	key, err := e.store.RevealAPIKey(ctx, id)
	if key != nil {
		t.Errorf("a refused reveal returned a key")
	}
	wantKind(t, "RevealAPIKey", err, errcode.Forbidden)
	if len(e.audit.entries) != before+1 || lastEntry(t, e).Result != audit.Refused {
		t.Errorf("audit = %s, want one refusal", e.audit.text())
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestRevealRefusesARequestWithoutALoginSession(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-reveal-method")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []requestctx.AuthMethod{
		requestctx.AuthMethodUnknown, requestctx.AuthMethodPersonalToken, requestctx.AuthMethodCLIToken,
		requestctx.AuthMethodAppAccessToken, requestctx.AuthMethodAppCookie,
	} {
		wantRefused(t, e, withMethod(actorCtx(u, rbac.User), method), created.ID)
	}
}

// domainAdmin makes a user with a role of the domain of owner that holds the UPDATE on the users
// of the domain, owner included, and checks that the gate allows it.
func domainAdmin(t *testing.T, e *env, owner entity.UserID) entity.UserID {
	t.Helper()
	admin := insertUser(t, e.pool, "chat-reveal-domain-admin")
	var domain uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT domain_id FROM users WHERE id = $1`, owner.UUID()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	var node, role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('domain', $1) RETURNING id`, domain).Scan(&node); err != nil {
		t.Fatal(err)
	}
	exec(t, e.pool, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
	exec(t, e.pool, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT $1, id, false FROM virtual_entities WHERE entity_type = 'user' AND entity_id = $2`, node, owner.UUID())
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('domain-admin-' || gen_random_uuid()::text, 'custom', 'ready', 'domain', $1) RETURNING id`, domain).Scan(&role); err != nil {
		t.Fatal(err)
	}
	exec(t, e.pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.UserKind{}.Type()), int16(rbac.PermissionUpdate))
	exec(t, e.pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, admin.UUID(), role)

	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return gate.Single(actorCtx(admin, rbac.User), tx, chatconnection.RevealAPIKeyOperation(), owner.Runtime())
	})
	if err != nil {
		t.Fatalf("the domain admin has no UPDATE on the owner: %v", err)
	}
	return admin
}

// A domain admin with the UPDATE on the owner is refused as any other user.
func TestRevealRefusesADomainAdminOfTheOwner(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-reveal-managed")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := sessionCtx(domainAdmin(t, e, u), rbac.User)
	missing := entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
	ofOwner := wantRefused(t, e, ctx, created.ID)
	ofNone := wantRefused(t, e, ctx, missing)
	if ofOwner != ofNone {
		t.Errorf("another user = %q, no row = %q", ofOwner, ofNone)
	}
}

// The connection of another user and an id of no row are the same error for every role.
func TestRevealRefusesEveryUserButTheOwner(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-reveal-own")
	other := owner(t, e.pool, "chat-reveal-other")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
	for _, role := range []rbac.SystemRole{rbac.User, rbac.Monitor, rbac.Superadmin} {
		ofOther := wantRefused(t, e, sessionCtx(other, role), created.ID)
		ofNone := wantRefused(t, e, sessionCtx(other, role), missing)
		if ofOther != ofNone {
			t.Errorf("%v: another user = %q, no row = %q", role, ofOther, ofNone)
		}
	}
}

func TestRevealRefusesARequestThatActsAsAnotherUser(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-reveal-actas")
	admin := insertUser(t, e.pool, "chat-reveal-admin")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := actingCtx(requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}, requestctx.ActorUser{ID: u, Role: rbac.User})
	wantRefused(t, e, withMethod(ctx, requestctx.AuthMethodLoginSession), created.ID)
}

// A key that cannot be decrypted, as with no key encryption key or a value of another row, is a
// failure that names neither the key nor the stored value.
func TestRevealFailsWithoutTheKeyWhenTheValueDoesNotDecrypt(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-reveal-decrypt")
	ctx := sessionCtx(u, rbac.User)
	one, err := e.store.Create(ctx, create("one"))
	if err != nil {
		t.Fatal(err)
	}
	two, err := e.store.Create(ctx, create("two"))
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT api_key FROM chat_connections WHERE id = $1`, one.ID.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	noKEK, err := secret.NewPool(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	without, err := chatconnectionstore.New(chatconnectionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: e.audit, Positions: writepos.New()},
		Secrets:  noKEK,
	})
	if err != nil {
		t.Fatal(err)
	}
	fails := func(name string, s *chatconnectionstore.Store, id chatconnection.ID) {
		t.Helper()
		key, err := s.RevealAPIKey(ctx, id)
		if err == nil || key != nil {
			t.Fatalf("%s: RevealAPIKey = %v, %v", name, key, err)
		}
		if text := err.Error(); strings.Contains(text, plainKey) || strings.Contains(text, stored) {
			t.Errorf("%s: the error holds the key: %s", name, text)
		}
		if entry := lastEntry(t, e); entry.Result != audit.Failed || strings.Contains(entry.Description, stored) {
			t.Errorf("%s: audit entry = %+v", name, entry)
		}
	}
	fails("no key encryption key", without, one.ID)
	exec(t, e.pool, `UPDATE chat_connections SET api_key = $1 WHERE id = $2`, stored, two.ID.UUID())
	fails("the value of another row", e.store, two.ID)
}
