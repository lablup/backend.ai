// Package storagepolicystoretest makes a storage policy the user default through the store, for the tests of
// other stores. The gate is the real one and the actor is a superadmin. The audit record is dropped.
package storagepolicystoretest

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	storagepolicystore "github.com/lablup/backend.ai/internal/store/api/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// MakeUserDefault creates a storage policy named name and sets it as the user default with an
// update of the store, which takes the mark from the former default. It returns the policy id.
func MakeUserDefault(t *testing.T, pool *pgxpool.Pool, name string) entity.StoragePolicyID {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := storagepolicystore.New(storagepolicystore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-default")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	admin := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(admin, admin))
	p, err := s.Create(ctx, storagepolicy.CreateInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, p.ID, storagepolicy.UpdateInput{IsUserDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	return p.ID
}
