package errorlogstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	errorlogstore "github.com/lablup/backend.ai/internal/store/api/errorlog"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type dropAudit struct{ entries *[]audit.Entry }

func (d dropAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	if d.entries != nil {
		*d.entries = append(*d.entries, e)
	}
	return nil
}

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
	user := insertUser(t, pool, "error-log-user")
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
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
	spec, orders := errorlogstore.SpecOf(s)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestScopedSearchOfAnotherUserIsRefused(t *testing.T) {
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
	owner := insertUser(t, pool, "error-log-owner")
	other := insertUser(t, pool, "error-log-other")
	u := requestctx.ActorUser{ID: other, Role: rbac.User}
	ctx := requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
	_, err = s.ScopedSearch(ctx, errorlog.ScopedSearchInput{UserID: owner})
	if err == nil {
		t.Fatal("ScopedSearch of the error logs of another user succeeded")
	}
}

func insertUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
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

func TestCreateRecordsTheOwnerOnce(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	var entries []audit.Entry
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: dropAudit{entries: &entries}, Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	user := insertUser(t, pool, "error-log-audit")
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithRequestID(context.Background(), "request-2")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || len(entries[0].Targets) != 1 {
		t.Fatalf("audit entries = %+v, want one entry with the owner once", entries)
	}
}

func TestSearchByAnEmptyRequestStatusFilterIsInvalidInput(t *testing.T) {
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
	user := insertUser(t, pool, "error-log-empty-filter")
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
	in := errorlog.SearchInput{Filter: errorlog.Filter{RequestStatus: &query.IntFilter{}}}
	_, err = s.GlobalSearch(ctx, in)
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("GlobalSearch with requestStatus: {} = %v, want InvalidInput", err)
	}
}
