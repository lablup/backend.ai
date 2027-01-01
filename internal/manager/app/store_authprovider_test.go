package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/webhook"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	authproviderstore "github.com/lablup/backend.ai/internal/store/api/authprovider"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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

// newStoreWebhook builds the store whose login method kinds are the webhook.
func newStoreWebhook(t *testing.T) (*authproviderstore.Store, context.Context) {
	t.Helper()
	pool := migrationtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := authproviderstore.New(authproviderstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		Kinds:    authplugintest.Register(t, webhook.Provider{}),
		Secrets:  secrets,
		Switcher: &storeSwitcher{enabled: map[entityext.Name]bool{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := seed.NewUser(t, pool, seed.User{Domain: seed.NewDomain(t, pool, seed.Domain{})})
	return store, actorContext(t.Context(), admin, rbac.Superadmin)
}

// An instance of the kind webhook needs its signing secret, whether it is given at the create or
// removed by an update.
func TestAWebhookInstanceNeedsItsSigningSecret(t *testing.T) {
	t.Parallel()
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
