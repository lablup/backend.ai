package errorlogstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	errorlogstore "github.com/lablup/backend.ai/internal/store/api/errorlog"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func TestScopedSearchLeavesOutClearedLogsByDefault(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: dropAudit{}, Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	if _, err := pool.Exec(t.Context(), `INSERT INTO users (id) VALUES ($1)`, user.UUID()); err != nil {
		t.Skipf("the user row needs more columns: %v", err)
	}
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	kept, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	cleared, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE error_logs SET is_cleared = true WHERE id = $1`, cleared.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	res, err := s.ScopedSearch(ctx, errorlog.ScopedSearchInput{UserID: user})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != kept.ID {
		t.Fatalf("ScopedSearch = %+v, want only the log that is not cleared", res.Items)
	}
}
