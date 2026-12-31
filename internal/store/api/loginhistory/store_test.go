package loginhistorystore_test

import (
	"context"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginhistory"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	loginhistorystore "github.com/lablup/backend.ai/internal/store/api/loginhistory"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func newStore(t *testing.T, pool *pgxpool.Pool) *loginhistorystore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := loginhistorystore.New(loginhistorystore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-login")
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

// attempt is the result and the client address of a history row of a test.
type attempt struct{ result, ip string }

func insertHistory(t *testing.T, pool *pgxpool.Pool, user entity.UserID, a attempt) {
	t.Helper()
	exec(t, pool, `INSERT INTO login_history (user_id, domain_id, result, client_ip)
		SELECT id, domain_id, $2, $3::inet FROM users WHERE id = $1`, user.UUID(), a.result, a.ip)
}

func TestTheHistoryIsReadByTheOwnerAndTheSuperadminOnly(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "lh-gate-owner")
	other := insertUser(t, pool, "lh-gate-other")
	addNode(t, pool, owner)
	addNode(t, pool, other)
	grantSelf(t, pool, owner, rbac.PermissionRead)
	insertHistory(t, pool, owner, attempt{"success", "192.0.2.10"})
	insertHistory(t, pool, owner, attempt{"failed_blocked", "192.0.2.11"})

	res, err := s.MySearch(actorCtx(owner, rbac.User), loginhistory.SearchInput{})
	if err != nil || res.Total != 2 || res.Items[0].DomainID == nil {
		t.Fatalf("MySearch = %+v, %v; want the 2 rows with the domain", res, err)
	}
	if _, err := s.ScopedSearch(actorCtx(other, rbac.User), loginhistory.ScopedSearchInput{UserIDs: []entity.UserID{owner}}); err == nil {
		t.Fatal("ScopedSearch of another user: want a refusal")
	}
	if _, err := s.GlobalSearch(actorCtx(other, rbac.User), loginhistory.SearchInput{}); err == nil {
		t.Fatal("GlobalSearch: want a refusal")
	}
	if _, err := s.GlobalAggregate(actorCtx(other, rbac.User), loginhistory.AggregateInput{}); err == nil {
		t.Fatal("GlobalAggregate: want a refusal")
	}
	all, err := s.GlobalSearch(actorCtx(other, rbac.Superadmin), loginhistory.SearchInput{})
	if err != nil || all.Total < 2 {
		t.Fatalf("GlobalSearch of a superadmin = %+v, %v; want the rows", all, err)
	}
}

func TestTheAggregateCountsByResult(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "lh-aggregate")
	insertHistory(t, pool, user, attempt{"success", "192.0.2.20"})
	insertHistory(t, pool, user, attempt{"success", "192.0.2.21"})
	insertHistory(t, pool, user, attempt{"logout", "192.0.2.22"})
	uid := user.UUID()
	filter := loginhistory.Filter{UserID: &query.UUIDFilter{Equals: &uid}}
	res, err := s.GlobalAggregate(actorCtx(user, rbac.Superadmin), loginhistory.AggregateInput{
		Filter:  filter,
		GroupBy: []query.Group[loginhistory.GroupField]{{Field: loginhistory.GroupResult}},
		Order:   []query.Order[loginhistory.AggregatePart]{{Field: loginhistory.PartCount, Direction: query.Desc}},
	})
	if err != nil || res.Total.Count != 3 || len(res.Groups) != 2 || res.Groups[0].Values.Count != 2 {
		t.Fatalf("GlobalAggregate = %+v, %v; want 3 rows in 2 groups, the larger first", res, err)
	}
}

func TestTheCursorSearchIsNewestFirstAndSkipsTheSettleWindow(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "lh-cursor")
	for _, age := range []string{"3 hours", "2 hours", "1 hour"} {
		exec(t, pool, `INSERT INTO login_history (user_id, result, created_at) VALUES ($1, 'success', now() - $2::interval)`, user.UUID(), age)
	}
	exec(t, pool, `INSERT INTO login_history (user_id, result) VALUES ($1, 'success')`, user.UUID())
	uid := user.UUID()
	limit := 2
	page, err := s.GlobalCursorSearch(actorCtx(user, rbac.Superadmin), loginhistory.CursorSearchInput{
		Filter: loginhistory.Filter{UserID: &query.UUIDFilter{Equals: &uid}}, Limit: &limit,
	})
	if err != nil || len(page.Items) != 2 || !page.HasNext {
		t.Fatalf("first page = %+v, %v; want 2 rows and a next page", page, err)
	}
	if !page.Items[0].History.CreatedAt.After(page.Items[1].History.CreatedAt) {
		t.Fatalf("the first page is not newest first: %+v", page.Items)
	}
	next, err := s.GlobalCursorSearch(actorCtx(user, rbac.Superadmin), loginhistory.CursorSearchInput{
		Filter: loginhistory.Filter{UserID: &query.UUIDFilter{Equals: &uid}}, After: &page.Items[1].Cursor, Limit: &limit,
	})
	if err != nil || len(next.Items) != 1 || next.HasNext {
		t.Fatalf("second page = %+v, %v; want the last row of the 3 that settled", next, err)
	}
}

func TestTheClientAddressIsMaskedByThePolicy(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "lh-mask")
	exec(t, pool, `DELETE FROM client_ip_masking_policies WHERE target_type = 'login_history'`)
	exec(t, pool, `INSERT INTO client_ip_masking_policies (target_type, mode, ipv4_prefix) VALUES ('login_history', 'truncate', 24)`)
	insertHistory(t, pool, user, attempt{"success", "192.0.2.77"})
	res, err := s.MySearch(actorCtx(user, rbac.Superadmin), loginhistory.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ClientIP == nil || *res.Items[0].ClientIP != "192.0.2.0" {
		t.Fatalf("MySearch = %+v, %v; want the address cut to /24", res.Items, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := loginhistorystore.SpecOf(newStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := pipeline.Env{
		Pools:     db.NewPools(nil, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Positions: writepos.New(),
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		env := full
		drop(&env)
		if _, err := loginhistorystore.New(loginhistorystore.Deps{Pipeline: env}); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := loginhistorystore.New(loginhistorystore.Deps{Pipeline: full}); err != nil {
		t.Errorf("complete env: %v", err)
	}
}
