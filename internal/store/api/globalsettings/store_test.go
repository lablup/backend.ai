package globalsettingsstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	globalsettingsstore "github.com/lablup/backend.ai/internal/store/api/globalsettings"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func userCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestASignedInUserReadsTheDefault(t *testing.T) {
	pool := dbtest.New(t)
	store, err := globalsettingsstore.New(globalsettingsstore.Deps{Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, "")}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Read(userCtx())
	if err != nil || got.MaxAccessTokenLifetimeDays != 365 || got.UpdatedAt.IsZero() {
		t.Fatalf("Read = %+v, %v, want 365 days", got, err)
	}
	if _, err := store.Read(t.Context()); !errors.Is(err, errcode.Unauthorized) {
		t.Fatalf("Read with no acting user = %v, want Unauthorized", err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM global_settings`); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Read(userCtx()); err == nil {
		t.Fatalf("Read with no row = %+v, want an error", got)
	}
}
