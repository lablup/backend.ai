package sshkeystore_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	sshkeystore "github.com/lablup/backend.ai/internal/store/api/sshkey"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func newStore(t *testing.T, pool *pgxpool.Pool) *sshkeystore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := sshkeystore.New(sshkeystore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: dropAudit{}, Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-ssh")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func insertUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name)
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// addNode adds the permission graph node of the user, which owns and governs itself.
func addNode(t *testing.T, pool *pgxpool.Pool, user entity.UserID) {
	t.Helper()
	var node uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`,
		string(entity.UserKind{}.Type()), user.UUID()).Scan(&node)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, node)
	exec(t, pool, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
}

// grantSelf gives the user a role of its own scope that holds the permission on the user type.
func grantSelf(t *testing.T, pool *pgxpool.Pool, user entity.UserID, p rbac.Permission) {
	t.Helper()
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(user.Runtime().Type), user.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.UserKind{}.Type()), int16(p))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
}

// key is one valid public key line of a test.
func key(n int) string {
	typ := "ssh-ed25519"
	blob := []byte{0, 0, 0, byte(len(typ))}
	blob = append(blob, typ...)
	blob = append(blob, 0, 0, 0, 32)
	blob = append(blob, make([]byte, 31)...)
	blob = append(blob, byte(n))
	return fmt.Sprintf("%s %s test-%d", typ, base64.StdEncoding.EncodeToString(blob), n)
}

func TestTheFirstKeyIsTheDefaultAndTheDefaultSwitches(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ssh-switch")
	ctx := actorCtx(user, rbac.Superadmin)

	first, err := s.Create(ctx, sshkey.CreateInput{UserID: user, PublicKey: key(1)})
	if err != nil || !first.IsDefault {
		t.Fatalf("first Create = %+v, %v; want the default", first, err)
	}
	second, err := s.Create(ctx, sshkey.CreateInput{UserID: user, PublicKey: key(2)})
	if err != nil || second.IsDefault {
		t.Fatalf("second Create = %+v, %v; want a key that is not the default", second, err)
	}
	switched, err := s.Update(ctx, second.ID)
	if err != nil || !switched.IsDefault {
		t.Fatalf("Update = %+v, %v; want the default", switched, err)
	}
	got, err := s.Get(ctx, first.ID)
	if err != nil || got.IsDefault {
		t.Fatalf("Get of the previous default = %+v, %v; want a key that is not the default", got, err)
	}
	if _, err := s.Purge(ctx, second.ID); err != nil {
		t.Fatalf("Purge of the default: %v", err)
	}
	got, err = s.Get(ctx, first.ID)
	if err != nil || got.IsDefault {
		t.Fatalf("after the purge of the default, Get = %+v, %v; want no key made the default", got, err)
	}
}

func TestThePrivateKeyIsNeverRead(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ssh-private")
	ctx := actorCtx(user, rbac.Superadmin)
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO ssh_keypairs (user_id, public_key, private_key, is_default) VALUES ($1, $2, 'PRIVATE-KEY-MARK', true) RETURNING id`,
		user.UUID(), key(3)).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, entity.NewFieldID[entity.SSHKeyKind](id))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.ScopedSearch(ctx, sshkey.ScopedSearchInput{UserIDs: []entity.UserID{user}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprintf("%+v %+v", got, res.Items), "PRIVATE-KEY-MARK") {
		t.Fatalf("a result holds the private key: %+v %+v", got, res.Items)
	}
}

func TestAnotherUserDoesNotReachTheKeys(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "ssh-gate-owner")
	other := insertUser(t, pool, "ssh-gate-other")
	addNode(t, pool, owner)
	addNode(t, pool, other)
	grantSelf(t, pool, owner, rbac.PermissionRead)
	grantSelf(t, pool, owner, rbac.PermissionUpdate)
	created, err := s.Create(actorCtx(owner, rbac.Superadmin), sshkey.CreateInput{UserID: owner, PublicKey: key(4)})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("the owner reads its key", func(t *testing.T) {
		res, err := s.MySearch(actorCtx(owner, rbac.User), sshkey.SearchInput{})
		if err != nil || len(res.Items) != 1 || res.Items[0].ID != created.ID {
			t.Fatalf("MySearch = %+v, %v; want the key", res.Items, err)
		}
	})
	t.Run("another user cannot search the keys", func(t *testing.T) {
		_, err := s.ScopedSearch(actorCtx(other, rbac.User), sshkey.ScopedSearchInput{UserIDs: []entity.UserID{owner}})
		if kind, _ := errcode.KindOf(err); kind == "" {
			t.Fatalf("ScopedSearch = %v, want a refusal", err)
		}
	})
	t.Run("another user cannot get, switch or delete the key", func(t *testing.T) {
		ctx := actorCtx(other, rbac.User)
		if _, err := s.Get(ctx, created.ID); err == nil {
			t.Error("Get: want a refusal")
		}
		if _, err := s.Update(ctx, created.ID); err == nil {
			t.Error("Update: want a refusal")
		}
		if _, err := s.Purge(ctx, created.ID); err == nil {
			t.Error("Purge: want a refusal")
		}
		res, err := s.PartialBulkPurge(ctx, []entity.SSHKeyID{created.ID})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
			t.Errorf("PartialBulkPurge = %+v, %v; want the key failed", res, err)
		}
	})
	t.Run("another user cannot register a key for the user", func(t *testing.T) {
		if _, err := s.Create(actorCtx(other, rbac.User), sshkey.CreateInput{UserID: owner, PublicKey: key(5)}); err == nil {
			t.Fatal("Create: want a refusal")
		}
	})
}

func TestAKeyOfAUserThatIsNotReadyIsAConflict(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ssh-not-ready")
	exec(t, pool, `UPDATE users SET state = 'deleted', deleted_at = now() WHERE id = $1`, user.UUID())
	_, err := s.Create(actorCtx(user, rbac.Superadmin), sshkey.CreateInput{UserID: user, PublicKey: key(6)})
	if kind, _ := errcode.KindOf(err); kind != errcode.Conflict {
		t.Fatalf("Create = %v, want Conflict", err)
	}
}

func TestAKeyThatCannotBeParsedIsInvalidInput(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ssh-invalid")
	_, err := s.Create(actorCtx(user, rbac.Superadmin), sshkey.CreateInput{UserID: user, PublicKey: "not a key"})
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("Create = %v, want InvalidInput", err)
	}
}

// The orders of ssh_keypairs have no index (created_at, id) or (updated_at): every order is left
// out until a migration adds them.
func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := sshkeystore.SpecOf(newStore(t, pool))
	delete(orders, sshkey.OrderCreatedAt)
	delete(orders, sshkey.OrderUpdatedAt)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}
