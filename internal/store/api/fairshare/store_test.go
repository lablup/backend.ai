package fairsharestore_test

import (
	"context"
	"errors"
	"math/big"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	fairsharestore "github.com/lablup/backend.ai/internal/store/api/fairshare"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// owners is the PermissionReader of the tests: the bits a user holds on the owners it names.
type owners map[entity.RuntimeID]rbac.Permission

func (o owners) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = o[id]
	}
	return out, nil
}

func (owners) Governed(context.Context, pgx.Tx, requestctx.ActorUser, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, nil
}

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool  *pgxpool.Pool
	store *fairsharestore.Store
	grant owners
	admin context.Context
	user  context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	grant := owners{}
	store, err := fairsharestore.New(fairsharestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grant, singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: pool, store: store, grant: grant, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func scan(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func tail() string { return uuid.Must(uuid.NewV7()).String()[24:] }

// resourceGroup makes a resource group whose scheduling profile has the default weight 1.5.
func (e *env) resourceGroup(t *testing.T) entity.ResourceGroupID {
	t.Helper()
	profile := scan(t, e.pool, `INSERT INTO scheduling_profiles (name, scheduler, handler_options, fair_share_default_weight) VALUES ($1, 'fifo', '{}', 1.5) RETURNING id`, "sp"+tail())
	return entity.NewID[entity.ResourceGroupKind](scan(t, e.pool, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile))
}

func (e *env) domain(t *testing.T) entity.DomainID {
	t.Helper()
	return entity.NewID[entity.DomainKind](scan(t, e.pool, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "d"+tail()))
}

func (e *env) project(t *testing.T, domain entity.DomainID) entity.ProjectID {
	t.Helper()
	policy := "pp" + tail()
	exec(t, e.pool, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	return entity.NewID[entity.ProjectKind](scan(t, e.pool, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, "p"+tail(), policy, domain.UUID()))
}

func (e *env) user_(t *testing.T, domain entity.DomainID) entity.UserID {
	t.Helper()
	name := "u" + tail()
	exec(t, e.pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	return entity.NewID[entity.UserKind](scan(t, e.pool, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp
		RETURNING id`, name, domain.UUID()))
}

func (e *env) allow(rg entity.ResourceGroupID, p rbac.Permission) { e.grant[rg.Runtime()] = p }

func scope(rgs ...entity.ResourceGroupID) fairshare.ScopedSearchInput {
	return fairshare.ScopedSearchInput{ResourceGroups: rgs}
}

func dec(s string) *query.Decimal {
	d := query.Decimal(s)
	return &d
}

func TestScopedSearchOfAProjectWithNoRowGivesTheDefaults(t *testing.T) {
	e := newEnv(t)
	rg, dom := e.resourceGroup(t), e.domain(t)
	p := e.project(t, dom)
	e.allow(rg, rbac.PermissionRead)
	res, err := e.store.Projects().ScopedSearch(e.user, scope(rg))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Total != 1 {
		t.Fatalf("items = %+v, total = %d, want the one project", res.Items, res.Total)
	}
	got := res.Items[0]
	if got.ProjectID != p || got.DomainID != dom || got.ResourceGroupID != rg {
		t.Fatalf("share = %+v, want project %v of domain %v in %v", got, p, dom, rg)
	}
	if got.Weight != nil || !sameNumber(got.EffectiveWeight, "1.5") {
		t.Fatalf("weight = %v, effective = %v, want no weight and the weight of the profile 1.5", got.Weight, got.EffectiveWeight)
	}
	if got.Snapshot.FairShareFactor != fairshare.DefaultFairShareFactor || got.CreatedAt != nil || got.Snapshot.LastCalculatedAt != nil {
		t.Fatalf("snapshot = %+v, want the default snapshot", got.Snapshot)
	}
}

func TestScopedSearchOfADomainWithNoRowGivesTheDefaults(t *testing.T) {
	e := newEnv(t)
	rg, dom := e.resourceGroup(t), e.domain(t)
	e.allow(rg, rbac.PermissionRead)
	res, err := e.store.Domains().ScopedSearch(e.user, fairshare.ScopedSearchInput{
		ResourceGroups: scope(rg).ResourceGroups,
		SearchInput:    fairshare.SearchInput{Filter: fairshare.Filter{DomainID: &query.UUIDFilter{Equals: ptr(dom.UUID())}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].DomainID != dom || res.Items[0].Weight != nil || !sameNumber(res.Items[0].EffectiveWeight, "1.5") {
		t.Fatalf("items = %+v, want the default fair share of the domain", res.Items)
	}
}

func ptr[T any](v T) *T { return &v }

func TestScopedSearchWithoutTheReadOfTheResourceGroupIsRefused(t *testing.T) {
	e := newEnv(t)
	rg := e.resourceGroup(t)
	if _, err := e.store.Projects().ScopedSearch(e.user, scope(rg)); err == nil {
		t.Fatal("a scoped search without the READ of the resource group succeeded")
	}
}

func TestUpsertSetsTheWeightAndKeepsOneRow(t *testing.T) {
	e := newEnv(t)
	rg, dom := e.resourceGroup(t), e.domain(t)
	p := e.project(t, dom)
	e.allow(rg, rbac.PermissionUpdate)
	for _, w := range []*query.Decimal{dec("2.5"), dec("4"), nil} {
		got, err := e.store.Projects().Upsert(e.user, fairshare.UpsertProjectWeight{ResourceGroupID: rg, ProjectID: p, Weight: w})
		if err != nil {
			t.Fatal(err)
		}
		if (got.Weight == nil) != (w == nil) {
			t.Fatalf("weight = %v, want %v", got.Weight, w)
		}
		if w == nil && !sameNumber(got.EffectiveWeight, "1.5") {
			t.Fatalf("effective weight = %v, want the weight of the profile", got.EffectiveWeight)
		}
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM project_fair_shares WHERE resource_group_id = $1 AND project_id = $2`, rg.UUID(), p.UUID()).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows = %d, %v, want one", n, err)
	}
}

func TestUpsertOfADomainThatDoesNotExistIsNotFound(t *testing.T) {
	e := newEnv(t)
	rg := e.resourceGroup(t)
	e.allow(rg, rbac.PermissionUpdate)
	_, err := e.store.Domains().Upsert(e.user, fairshare.UpsertDomainWeight{ResourceGroupID: rg, DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())), Weight: dec("2")})
	if !errors.Is(err, errcode.NotFound) {
		t.Fatalf("err = %v, want NotFound", err)
	}
}

func TestUpsertOfAUserWhoIsNotAMemberIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	rg, dom := e.resourceGroup(t), e.domain(t)
	p, u := e.project(t, dom), e.user_(t, dom)
	e.allow(rg, rbac.PermissionUpdate)
	_, err := e.store.Users().Upsert(e.user, fairshare.UpsertUserWeight{ResourceGroupID: rg, UserID: u, ProjectID: p, Weight: dec("2")})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
}

func TestAtomicBulkUpsertSetsAllOrNone(t *testing.T) {
	e := newEnv(t)
	rg, dom := e.resourceGroup(t), e.domain(t)
	p := e.project(t, dom)
	e.allow(rg, rbac.PermissionUpdate)
	_, err := e.store.Projects().AtomicBulkUpsert(e.user, fairshare.BulkUpsertProjectWeights{ResourceGroupID: rg, Items: []fairshare.ProjectWeightItem{
		{ProjectID: p, Weight: dec("3")},
		{ProjectID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())), Weight: dec("3")},
	}})
	if err == nil {
		t.Fatal("a bulk upsert with a project that does not exist succeeded")
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM project_fair_shares WHERE resource_group_id = $1`, rg.UUID()).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows = %d, %v, want none: the first item must roll back", n, err)
	}
}

func TestGlobalSearchFiltersProjectsByDomain(t *testing.T) {
	e := newEnv(t)
	rg := e.resourceGroup(t)
	d1, d2 := e.domain(t), e.domain(t)
	p1, p2 := e.project(t, d1), e.project(t, d2)
	e.allow(rg, rbac.PermissionUpdate)
	for _, p := range []entity.ProjectID{p1, p2} {
		if _, err := e.store.Projects().Upsert(e.user, fairshare.UpsertProjectWeight{ResourceGroupID: rg, ProjectID: p, Weight: dec("2")}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.store.Projects().GlobalSearch(e.admin, fairshare.SearchInput{Filter: fairshare.Filter{
		ResourceGroupID: &query.UUIDFilter{Equals: ptr(rg.UUID())}, DomainID: &query.UUIDFilter{Equals: ptr(d1.UUID())},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ProjectID != p1 || res.Items[0].DomainID != d1 {
		t.Fatalf("items = %+v, want the project of the first domain", res.Items)
	}
}

func TestBulkGetGivesTheDefaultForAKeyWithNoRow(t *testing.T) {
	e := newEnv(t)
	rg, dom := e.resourceGroup(t), e.domain(t)
	e.allow(rg, rbac.PermissionRead)
	res, err := e.store.Domains().BulkGet(e.user, []fairshare.DomainKey{{ResourceGroupID: rg, DomainID: dom}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 0 || !sameNumber(res.Successes[0].EffectiveWeight, "1.5") {
		t.Fatalf("result = %+v, want the default fair share", res)
	}
}

// sameNumber compares two decimal numbers by value: the column has a scale, so 1.5 is read as 1.5000.
func sameNumber(got query.Decimal, want string) bool {
	a, ok := new(big.Rat).SetString(string(got))
	b, _ := new(big.Rat).SetString(want)
	return ok && a.Cmp(b) == 0
}

func TestGlobalOrdersHaveAnIndex(t *testing.T) {
	e := newEnv(t)
	for name, of := range map[string]func(*fairsharestore.Store) (*search.Spec, search.OrderMap[fairshare.OrderField]){
		"domain": fairsharestore.DomainSpecOf, "project": fairsharestore.ProjectSpecOf, "user": fairsharestore.UserSpecOf,
	} {
		t.Run(name, func(t *testing.T) {
			spec, orders := of(e.store)
			searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
		})
	}
}
