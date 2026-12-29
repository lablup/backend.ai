package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/webhook"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	authproviderstore "github.com/lablup/backend.ai/internal/store/api/authprovider"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

type storeSwitcher struct{ enabled map[entityext.Name]bool }

func (s *storeSwitcher) ListsAll(context.Context) (bool, error) { return true, nil }
func (s *storeSwitcher) Enable(_ context.Context, _ entityext.Kind, name entityext.Name) (entityext.State, error) {
	s.enabled[name] = true
	return entityext.State{Name: name, Enabled: true}, nil
}
func (s *storeSwitcher) Disable(_ context.Context, _ entityext.Kind, name entityext.Name) (entityext.State, error) {
	s.enabled[name] = false
	return entityext.State{Name: name, Enabled: false}, nil
}
func storeAuthCtx(user entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}
func addStoreAuthUser(t *testing.T, pool *pgxpool.Pool) entity.UserID {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()[24:]
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ($1::text, 'ready') RETURNING id),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text || '@example.com', d.id, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM d, rp, sp
		RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// newStoreWebhook builds the store whose login method kinds are the webhook.
func newStoreWebhook(t *testing.T) (*authproviderstore.Store, context.Context) {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := authproviderstore.New(authproviderstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     clientipmaskingstoretest.Recorder(t),
		Graph:     graph.New(),
		Positions: writepos.New(),
		Kinds:     authplugintest.Register(t, webhook.Provider{}),
		Secrets:   secrets,
		Switcher:  &storeSwitcher{enabled: map[entityext.Name]bool{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, storeAuthCtx(addStoreAuthUser(t, pool), rbac.Superadmin)
}

// An instance of the kind webhook needs its signing secret, whether it is given at the create or
// removed by an update.
func TestAWebhookInstanceNeedsItsSigningSecret(t *testing.T) {
	store, admin := newStoreWebhook(t)
	in := authprovider.CreateInput{Slug: "hook", Kind: "webhook", Name: "hook", Settings: json.RawMessage(`{"url":"https://hook.example/auth"}`)}
	if _, err := store.Create(admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a webhook instance with no secret = %v, want InvalidInput", err)
	}
	in.Secret = json.RawMessage(`{"signing_secret":"k"}`)
	created, err := store.Create(admin, in)
	if err != nil {
		t.Fatal(err)
	}
	remove := authprovider.UpdateInput{Secret: json.RawMessage(`{"signing_secret":null}`)}
	if _, err := store.Update(admin, created.ID, remove); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("removing the signing secret = %v, want InvalidInput", err)
	}
}
