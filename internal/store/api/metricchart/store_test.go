package metricchartstore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	metricchartstore "github.com/lablup/backend.ai/internal/store/api/metricchart"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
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

// fakeQueries stands for the PromQL parser: it takes the query of the charts of the tests and
// refuses any other.
type fakeQueries struct{}

func (fakeQueries) CheckQuery(q string) error {
	if q != chartQuery {
		return errors.New("parse error: not the query of the tests")
	}
	return nil
}

const chartQuery = "sum(backendai_container_utilization)"

// keepAudit keeps the descriptions of the entries.
type keepAudit struct{ descriptions *[]string }

func (k keepAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	*k.descriptions = append(*k.descriptions, e.Description)
	return nil
}

func newStore(t *testing.T, pool *pgxpool.Pool, limit int) *metricchartstore.Store {
	t.Helper()
	return newAuditedStore(t, pool, limit, dropAudit{})
}

func newAuditedStore(t *testing.T, pool *pgxpool.Pool, limit int, recorder audit.Recorder) *metricchartstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := metricchartstore.New(metricchartstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
		Queries:  fakeQueries{},
	}, metricchartstore.Options{MaxPerUser: limit})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-chart")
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
	grant(t, pool, holding{holder: user, of: user}, p)
}

// holding is a user and the user whose scope its role is of.
type holding struct{ holder, of entity.UserID }

// grant gives the holder a role of the scope of the other user that holds the permission on the
// user type.
func grant(t *testing.T, pool *pgxpool.Pool, h holding, p rbac.Permission) {
	t.Helper()
	holder, user := h.holder, h.of
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(user.Runtime().Type), user.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.UserKind{}.Type()), int16(p))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, holder.UUID(), role)
}

func input(user entity.UserID, name string, rank int) metricchart.CreateInput {
	return metricchart.CreateInput{
		UserID: user, TargetType: metricchart.TargetSession, Source: metricchart.SourceSessionMetric,
		Name: name, Query: chartQuery, Rank: &rank,
	}
}

func names(res query.Result[metricchart.Chart]) []string {
	out := make([]string, len(res.Items))
	for i, c := range res.Items {
		out[i] = c.Name
	}
	return out
}

func TestTheSavedChartsComeBackByRank(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool, 0)
	user := insertUser(t, pool, "mc-order")
	ctx := actorCtx(user, rbac.Superadmin)

	target, unit := uuid.Must(uuid.NewV7()), "%"
	in := input(user, "second", 2)
	in.TargetID, in.Unit = &target, &unit
	second, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, input(user, "first", 1)); err != nil {
		t.Fatal(err)
	}
	res, err := s.MySearch(ctx, metricchart.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(res); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("names = %v", got)
	}
	got := res.Items[1]
	if got.TargetID == nil || *got.TargetID != target || got.Unit == nil || *got.Unit != unit || got.Query != in.Query {
		t.Fatalf("chart = %+v", got)
	}

	other := uuid.Must(uuid.NewV7())
	res, err = s.MySearch(ctx, metricchart.SearchInput{Filter: metricchart.Filter{TargetID: &query.UUIDFilter{NotEquals: &other}}})
	if err != nil || len(res.Items) != 2 {
		t.Fatalf("notEquals = %v, %v; want the chart with no target too", names(res), err)
	}

	updated, err := s.Update(ctx, second.ID, metricchart.UpdateInput{
		TargetID: patch.Null[uuid.UUID](), Unit: patch.Null[string](), Rank: patch.Set(0),
	})
	if err != nil || updated.TargetID != nil || updated.Unit != nil || updated.Rank != 0 || updated.Name != "second" {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	_, err = s.Update(ctx, second.ID, metricchart.UpdateInput{Source: patch.Set(metricchart.SourceAgentMetric)})
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("Update to node metrics of a session = %v, want InvalidInput", err)
	}
}

// chartReads runs every operation on the chart id of owner and returns its error, or for a bulk
// operation the error of the failed item.
func chartReads(ctx context.Context, s *metricchartstore.Store, owner entity.UserID, id metricchart.ID) map[string]error {
	out := map[string]error{}
	_, out["get"] = s.Get(ctx, id)
	res, err := s.BulkGet(ctx, []metricchart.ID{id})
	if err == nil && len(res.Failed) == 1 && len(res.Successes) == 0 {
		err = res.Failed[0].Err
	}
	out["bulk get"] = err
	_, out["update"] = s.Update(ctx, id, metricchart.UpdateInput{Name: patch.Set("taken")})
	_, out["purge"] = s.Purge(ctx, id)
	purged, err := s.PartialBulkPurge(ctx, []metricchart.ID{id})
	if err == nil && len(purged.Failed) == 1 && len(purged.Successes) == 0 {
		err = purged.Failed[0].Err
	}
	out["bulk purge"] = err
	_, out["search"] = s.ScopedSearch(ctx, metricchart.ScopedSearchInput{UserIDs: []entity.UserID{owner}})
	return out
}

func TestOnlyTheUserAndASuperadminReachTheCharts(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool, 0)
	owner := insertUser(t, pool, "mc-gate-owner")
	addNode(t, pool, owner)
	grantSelf(t, pool, owner, rbac.PermissionRead)
	grantSelf(t, pool, owner, rbac.PermissionUpdate)
	created, err := s.Create(actorCtx(owner, rbac.User), input(owner, "mine", 0))
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewFieldID[metricchart.Kind](uuid.Must(uuid.NewV7()))

	for name, tc := range map[string]struct {
		role rbac.SystemRole
		bits rbac.Permission
	}{
		"a member that reads the user":   {rbac.User, rbac.PermissionRead},
		"an admin that changes the user": {rbac.User, rbac.PermissionUpdate},
		"a monitor":                      {rbac.Monitor, rbac.PermissionUpdate},
	} {
		t.Run(name, func(t *testing.T) {
			other := insertUser(t, pool, "mc-other-"+uuid.Must(uuid.NewV7()).String())
			addNode(t, pool, other)
			grantSelf(t, pool, other, rbac.PermissionRead)
			grant(t, pool, holding{holder: other, of: owner}, rbac.PermissionRead)
			if tc.bits != rbac.PermissionRead {
				grant(t, pool, holding{holder: other, of: owner}, tc.bits)
			}
			ctx := actorCtx(other, tc.role)
			theirs, none := chartReads(ctx, s, owner, created.ID), chartReads(ctx, s, owner, missing)
			for op, err := range theirs {
				theirKind, _ := errcode.KindOf(err)
				noneKind, _ := errcode.KindOf(none[op])
				// The search names the user, not a chart.
				if theirKind == "" || (op != "search" && theirKind != noneKind) {
					t.Errorf("%s: %v for a chart of another user, %v for a missing id", op, err, none[op])
				}
			}
			_, err := s.ScopedSearch(ctx, metricchart.ScopedSearchInput{UserIDs: []entity.UserID{other, owner}})
			if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
				t.Errorf("ScopedSearch of itself and the user = %v, want InvalidInput", err)
			}
			if _, err := s.MySearch(ctx, metricchart.SearchInput{}); err != nil {
				t.Errorf("MySearch = %v", err)
			}
		})
	}
	mine, err := s.MySearch(actorCtx(owner, rbac.User), metricchart.SearchInput{})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].Name != "mine" {
		t.Fatalf("MySearch = %v, %v; want the chart unchanged", names(mine), err)
	}

	monitor := insertUser(t, pool, "mc-gate-monitor")
	own, err := s.Create(actorCtx(monitor, rbac.Superadmin), input(monitor, "of the monitor", 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(actorCtx(monitor, rbac.Monitor), own.ID); err != nil {
		t.Errorf("Get of its own chart by a monitor = %v", err)
	}

	for name, ctx := range map[string]context.Context{
		"the user":     actorCtx(owner, rbac.User),
		"a superadmin": actorCtx(monitor, rbac.Superadmin),
	} {
		c, err := s.Create(actorCtx(owner, rbac.User), input(owner, name, 0))
		if err != nil {
			t.Fatal(err)
		}
		for op, err := range chartReads(ctx, s, owner, c.ID) {
			// The purge deletes the chart, so the bulk purge after it finds none.
			if err != nil && op != "bulk purge" {
				t.Errorf("%s: %s = %v", name, op, err)
			}
		}
	}
}

func TestConcurrentCreatesDoNotPassTheLimit(t *testing.T) {
	pool := dbtest.New(t)
	const limit, tries = 3, 8
	s := newStore(t, pool, limit)
	user := insertUser(t, pool, "mc-limit")
	ctx := actorCtx(user, rbac.Superadmin)

	errs := make(chan error, tries)
	var wg sync.WaitGroup
	for range tries {
		wg.Go(func() {
			_, err := s.Create(ctx, input(user, "c", 0))
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	made := 0
	for err := range errs {
		if err == nil {
			made++
		} else if kind, _ := errcode.KindOf(err); kind != errcode.Conflict {
			t.Errorf("Create = %v, want Conflict", err)
		}
	}
	res, err := s.MySearch(ctx, metricchart.SearchInput{})
	if err != nil || made != limit || res.Total != limit {
		t.Fatalf("made %d, total %d, %v; want %d", made, res.Total, err, limit)
	}
}

func TestAChartLeavesWithItsUserAndStaysWithoutItsTarget(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool, 0)
	user := insertUser(t, pool, "mc-owner")
	target := insertUser(t, pool, "mc-target")
	ctx := actorCtx(user, rbac.Superadmin)
	in := input(user, "of a user", 0)
	id := target.UUID()
	in.TargetType, in.TargetID = metricchart.TargetUser, &id
	created, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `DELETE FROM users WHERE id = $1`, target.UUID())
	if got, err := s.Get(ctx, created.ID); err != nil || got.TargetID == nil || *got.TargetID != id {
		t.Fatalf("after the delete of the target, Get = %+v, %v", got, err)
	}
	exec(t, pool, `DELETE FROM users WHERE id = $1`, user.UUID())
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM metric_charts`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("charts after the delete of the user = %d, %v", n, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := metricchartstore.SpecOf(newStore(t, pool, 0))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// The purge of a user locks the user and then its charts by cascade. A write on a chart takes the
// same order, so it waits for the purge instead of deadlocking with it.
func TestAWriteWaitsForThePurgeOfTheUser(t *testing.T) {
	for name, write := range map[string]func(context.Context, *metricchartstore.Store, metricchart.ID) error{
		"update": func(ctx context.Context, s *metricchartstore.Store, id metricchart.ID) error {
			_, err := s.Update(ctx, id, metricchart.UpdateInput{Name: patch.Set("renamed")})
			return err
		},
		"purge": func(ctx context.Context, s *metricchartstore.Store, id metricchart.ID) error {
			_, err := s.Purge(ctx, id)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)
			s := newStore(t, pool, 0)
			user := insertUser(t, pool, "mc-lock-"+name)
			ctx := actorCtx(user, rbac.Superadmin)
			created, err := s.Create(ctx, input(user, "c", 0))
			if err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			if _, err := tx.Exec(t.Context(), `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, user.UUID()); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- write(ctx, s, created.ID) }()
			time.Sleep(500 * time.Millisecond) // the write now waits for the lock of the user
			if _, err := tx.Exec(t.Context(), `DELETE FROM users WHERE id = $1`, user.UUID()); err != nil {
				t.Fatalf("purge of the user: %v", err)
			}
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if kind, _ := errcode.KindOf(<-done); kind != errcode.NotFound {
				t.Fatalf("the write = %v, want NotFound", kind)
			}
		})
	}
}

func TestCreatesAndBulkPurgesDoNotDeadlock(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool, 0)
	users := []entity.UserID{insertUser(t, pool, "mc-bulk-a"), insertUser(t, pool, "mc-bulk-b")}
	ctx := actorCtx(users[0], rbac.Superadmin)

	for range 10 {
		var ids []metricchart.ID
		for _, u := range users {
			c, err := s.Create(ctx, input(u, "c", 0))
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, c.ID)
		}
		var wg sync.WaitGroup
		for _, u := range users {
			wg.Go(func() {
				if _, err := s.Create(ctx, input(u, "c", 0)); err != nil {
					t.Errorf("Create: %v", err)
				}
			})
		}
		wg.Go(func() {
			res, err := s.PartialBulkPurge(ctx, ids)
			if err != nil || len(res.Failed) != 0 {
				t.Errorf("PartialBulkPurge = %+v, %v", res.Failed, err)
			}
		})
		wg.Wait()
	}
}

func TestABulkPurgeRecordsTheChartOfEachEntry(t *testing.T) {
	pool := dbtest.New(t)
	var descriptions []string
	s := newAuditedStore(t, pool, 0, keepAudit{descriptions: &descriptions})
	user := insertUser(t, pool, "mc-audit")
	ctx := actorCtx(user, rbac.Superadmin)
	var ids []metricchart.ID
	for _, name := range []string{"a", "b"} {
		c, err := s.Create(ctx, input(user, name, 0))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	descriptions = nil
	if _, err := s.PartialBulkPurge(ctx, ids); err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		if len(descriptions) != len(ids) || !strings.Contains(descriptions[i], id.String()) {
			t.Fatalf("descriptions = %q, want one per chart %v", descriptions, ids)
		}
	}
}
