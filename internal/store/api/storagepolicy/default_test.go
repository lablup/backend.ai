package storagepolicystore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// updater makes a user that is not a superadmin and holds UPDATE on every storage policy through
// a role of the global scope, and returns its context.
func (e *env) updater(t *testing.T) context.Context {
	t.Helper()
	ctx := t.Context()
	name := "updater-" + uuid.Must(uuid.NewV7()).String()
	if _, err := e.pool.Exec(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready')`, name); err != nil {
		t.Fatal(err)
	}
	var userID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO users (username, email, domain_id, role, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', (SELECT id FROM domains WHERE name = $1), 'user', false,
		       (SELECT id FROM resource_policies LIMIT 1), (SELECT id FROM storage_policies LIMIT 1) RETURNING id`, name).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(ctx, e.pool)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := graph.New().ProvisionIn(ctx, tx, entity.NewID[entity.UserKind](userID).Runtime(), []entity.RuntimeID{singletons.Global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var roleID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+name, string(singletons.Global.Type), singletons.Global.UUID).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		roleID, string(storagepolicy.Type()), int16(rbac.PermissionUpdate)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, userID, roleID); err != nil {
		t.Fatal(err)
	}
	c := requestctx.WithRequestID(context.Background(), "request-4")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](userID), Role: rbac.User}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}

// A user that may update the policy but is not a superadmin changes its fields and cannot set a
// default mark.
func TestDefaultMarkNeedsTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	p := mustCreate(t, e, "marked")
	user := e.updater(t)
	if _, err := e.store.Update(user, p.ID, storagepolicy.UpdateInput{MaxVfolderCount: patch.Set(3)}); err != nil {
		t.Fatalf("an update that sets no mark = %v", err)
	}
	for _, in := range []storagepolicy.UpdateInput{{IsUserDefault: patch.Set(true)}, {IsProjectDefault: patch.Set(true)}} {
		if _, err := e.store.Update(user, p.ID, in); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("a mark set by a user with UPDATE = %v, want Forbidden", err)
		}
	}
	if _, err := e.store.Update(e.admin, p.ID, storagepolicy.UpdateInput{IsUserDefault: patch.Set(true)}); err != nil {
		t.Fatalf("a mark set by a superadmin = %v", err)
	}
}

func mustCreate(t *testing.T, e *env, name string) storagepolicy.StoragePolicy {
	t.Helper()
	p, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return p
}
