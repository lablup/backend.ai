package globalsettingsstore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	domain "github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	globalsettingsstore "github.com/lablup/backend.ai/internal/store/api/globalsettings"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// actingCtx is the context of a request of a user of role requester that acts as a user of
// role actedAs.
func actingCtx(requester, actedAs rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := func(role rbac.SystemRole) requestctx.ActorUser {
		return requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: role}
	}
	r := user(requester)
	a := r
	if actedAs != requester {
		a = user(actedAs)
	}
	return requestctx.WithActor(ctx, requestctx.UserActor(r, a))
}

func newStore(t *testing.T) (*globalsettingsstore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := globalsettingsstore.New(globalsettingsstore.Deps{Pipeline: pipeline.Env{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     clientipmaskingstoretest.Recorder(t),
		Positions: writepos.New(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	return store, pool
}

type auditRow struct{ status, description string }

// audits returns the audit entries of the updates in the order they were recorded.
func audits(t *testing.T, pool *pgxpool.Pool) []auditRow {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT status, description FROM audit_logs WHERE action_name = 'update_global_settings' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		if err := rows.Scan(&r.status, &r.description); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func days(n int) domain.UpdateInput {
	return domain.UpdateInput{MaxAccessTokenLifetimeDays: patch.Set(n)}
}

func TestUpdateRecordsASuccessARefusalAndAFailure(t *testing.T) {
	store, pool := newStore(t)
	admin := actingCtx(rbac.Superadmin, rbac.Superadmin)
	before, err := store.Read(admin)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Update(admin, days(30))
	if err != nil || got.MaxAccessTokenLifetimeDays != 30 || !got.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("Update = %+v, %v, want 30 days after %s", got, err, before.UpdatedAt)
	}
	kept, err := store.Update(admin, domain.UpdateInput{})
	if err != nil || kept.MaxAccessTokenLifetimeDays != 30 || !kept.UpdatedAt.Equal(got.UpdatedAt) {
		t.Fatalf("Update with no value = %+v, %v, want %+v", kept, err, got)
	}
	for name, ctx := range map[string]context.Context{
		"user":                           actingCtx(rbac.User, rbac.User),
		"monitor":                        actingCtx(rbac.Monitor, rbac.Monitor),
		"superadmin that acts as a user": actingCtx(rbac.Superadmin, rbac.User),
	} {
		if _, err := store.Update(ctx, days(7)); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("Update of a %s = %v, want Forbidden", name, err)
		}
	}
	if _, err := store.Update(admin, days(0)); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Update to 0 = %v, want InvalidInput", err)
	}
	after, err := store.Read(admin)
	if err != nil || after.MaxAccessTokenLifetimeDays != 30 || !after.UpdatedAt.Equal(got.UpdatedAt) {
		t.Fatalf("Read = %+v, %v, want %+v", after, err, got)
	}
	refused := auditRow{"denied", "(max_access_token_lifetime_days=7)"}
	want := []auditRow{
		{"success", "(max_access_token_lifetime_days=30)"},
		{"success", "(no value)"},
		refused, refused, refused,
		{"error", "(max_access_token_lifetime_days=0)"},
	}
	rows := audits(t, pool)
	if len(rows) != len(want) {
		t.Fatalf("audit entries = %+v, want %+v", rows, want)
	}
	for i, w := range want {
		if rows[i].status != w.status || !strings.HasSuffix(rows[i].description, w.description) {
			t.Errorf("audit entry %d = %+v, want %s ending %s", i, rows[i], w.status, w.description)
		}
	}
}

func TestConcurrentUpdatesKeepOneRowAndRecordBoth(t *testing.T) {
	store, pool := newStore(t)
	var wg sync.WaitGroup
	for _, n := range []int{10, 20} {
		wg.Go(func() {
			if _, err := store.Update(actingCtx(rbac.Superadmin, rbac.Superadmin), days(n)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var count, value int
	if err := pool.QueryRow(t.Context(), `SELECT count(*), max(max_access_token_lifetime_days) FROM global_settings`).Scan(&count, &value); err != nil {
		t.Fatal(err)
	}
	if count != 1 || value != 10 && value != 20 {
		t.Fatalf("rows = %d with %d days, want one row with 10 or 20", count, value)
	}
	if rows := audits(t, pool); len(rows) != 2 || rows[0].status != "success" || rows[1].status != "success" {
		t.Fatalf("audit entries = %+v, want two successes", rows)
	}
}
