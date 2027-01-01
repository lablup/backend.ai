package schedulingprofilestore_test

import (
	"context"
	"net/netip"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	schedulingprofilestore "github.com/lablup/backend.ai/internal/store/api/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

type listsNone struct{}

func (listsNone) ListsAll(context.Context) (bool, error) { return false, nil }

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	store       *schedulingprofilestore.Store
	pool        *pgxpool.Pool
	admin, user context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	kinds, err := schedulingprofile.NewKinds()
	if err != nil {
		t.Fatal(err)
	}
	store, err := schedulingprofilestore.New(schedulingprofilestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
		Kinds:    kinds,
		Lists:    listsNone{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func isKind(err error, want errcode.Kind) bool {
	k, ok := errcode.KindOf(err)
	return ok && k == want
}

func str(s string) *string { return &s }

func ptr[T any](v T) *T { return &v }

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	enabled, half, look := true, 3, 20
	v, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "p1", Changes: schedulingprofile.Changes{
		Scheduler:  str("drf"),
		Preemption: schedulingprofile.PreemptionChanges{Enabled: &enabled},
		FairShare:  schedulingprofile.FairShareChanges{HalfLifeDays: &half, LookbackDays: &look},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, v.ID)
	if err != nil || got.Scheduler != "drf" || !got.Preemption.Enabled || got.AgentSelector != schedulingprofile.DefaultAgentSelector {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	if got.FairShare.HalfLifeDays != half || got.FairShare.LookbackDays != look || got.FairShare.DefaultWeight == "" {
		t.Errorf("fair share = %+v, want half life %d and lookback %d", got.FairShare, half, look)
	}
}

func TestCreateWithAnUnregisteredSchedulerIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "p", Changes: schedulingprofile.Changes{Scheduler: str("nope")}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
}

func TestCreateAndSearchNeedTheGlobalPermission(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, schedulingprofile.CreateInput{Name: "by-user"}); !isKind(err, errcode.Forbidden) {
		t.Errorf("create by a user with no permission = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, schedulingprofile.SearchInput{}); !isKind(err, errcode.Forbidden) {
		t.Errorf("search by a user with no permission = %v, want Forbidden", err)
	}
}

func TestReplaceWeightsAndPurge(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceWeights(e.admin, v.ID, schedulingprofile.ReplaceWeightsInput{Weights: []schedulingprofile.Weight{{SlotName: "no-such-slot", Weight: "1"}}}); err == nil {
		t.Error("an unknown slot is invalid input")
	}
	if _, err := e.store.Purge(e.admin, v.ID); err != nil {
		t.Fatalf("Purge() = %v", err)
	}
	if _, err := e.store.Get(e.admin, v.ID); err == nil {
		t.Error("a purged profile is not found")
	}
}

func TestUpdateAndPurgeNeedTheIDPermission(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "guarded"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.user, v.ID, schedulingprofile.UpdateInput{Name: str("x")}); !isKind(err, errcode.Forbidden) {
		t.Errorf("update by a user with no permission = %v, want Forbidden", err)
	}
	if _, err := e.store.ReplaceWeights(e.user, v.ID, schedulingprofile.ReplaceWeightsInput{}); !isKind(err, errcode.Forbidden) {
		t.Errorf("replace weights by a user with no permission = %v, want Forbidden", err)
	}
	if _, err := e.store.Purge(e.user, v.ID); !isKind(err, errcode.Forbidden) {
		t.Errorf("purge by a user with no permission = %v, want Forbidden", err)
	}
	denied, err := e.store.PartialBulkUpdate(e.user, []schedulingprofile.UpdateItem{{ID: v.ID, Input: schedulingprofile.UpdateInput{Name: str("renamed")}}})
	if err != nil || len(denied.Successes) != 0 || len(denied.Failed) != 1 || !isKind(denied.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("partial bulk update by a user with no permission = %+v, %v, want one Forbidden failure", denied, err)
	}
	if _, err := e.store.Get(e.admin, v.ID); err != nil {
		t.Errorf("Get() after the denied writes = %v", err)
	}
}

func TestPartialBulkUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	a, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "b"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []schedulingprofile.UpdateItem{
		{ID: a.ID, Input: schedulingprofile.UpdateInput{Name: str("b")}},
		{ID: b.ID, Input: schedulingprofile.UpdateInput{Name: str("b")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].ID != b.ID || len(res.Failed) != 1 || res.Failed[0].ID != a.ID || !isKind(res.Failed[0].Err, errcode.Conflict) {
		t.Fatalf("PartialBulkUpdate = %+v, want b updated and a a Conflict failure", res)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.SchedulingProfileID{a.ID, b.ID})
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
	if _, err := e.store.Get(e.admin, a.ID); !isKind(err, errcode.NotFound) {
		t.Errorf("Get() after the purge = %v, want NotFound", err)
	}
}

func TestPurgeIsBlockedWhileTheProfileIsUsedOrDefault(t *testing.T) {
	e := newEnv(t)
	used, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "profile-in-use"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg-used', $1)`, used.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, used.ID); !isKind(err, errcode.Conflict) {
		t.Errorf("purge of a profile a resource group uses = %v, want Conflict", err)
	}
	def, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "profile-made-default"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE scheduling_profiles SET is_default = false`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE scheduling_profiles SET is_default = true WHERE id = $1`, def.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, def.ID); !isKind(err, errcode.Conflict) {
		t.Errorf("purge of the default profile = %v, want Conflict", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := schedulingprofilestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestGlobalSearchReadsEveryColumn(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "searched", Changes: schedulingprofile.Changes{
		Scheduler:                            str("drf"),
		AgentSelector:                        str("concentrated"),
		PendingTimeoutSeconds:                ptr(12.5),
		AllowFractionalResourceFragmentation: ptr(false),
		DefaultTier:                          ptr(2),
		DefaultPriority:                      ptr(7),
		DefaultIsPreemptible:                 ptr(true),
		DefaultAgentSelectionPolicy:          ptr(schedulingprofile.PolicyPreferred),
		CudaShareUnitMemory:                  ptr(int64(1 << 30)),
		Preemption: schedulingprofile.PreemptionChanges{
			Enabled:           ptr(true),
			Order:             ptr(schedulingprofile.OrderNewest),
			Mode:              ptr(schedulingprofile.ModeReschedule),
			MinRuntimeSeconds: ptr(33.5),
			VictimScope:       ptr(schedulingprofile.ScopeDomain),
		},
		FairShare: schedulingprofile.FairShareChanges{HalfLifeDays: ptr(5), LookbackDays: ptr(9), DefaultWeight: str("7.25")},
		Deployment: schedulingprofile.DeploymentChanges{
			DefaultAgentSelectionPolicy:    ptr(schedulingprofile.PolicyStrict),
			DefaultDeployingTimeoutSeconds: ptr(77),
			RouteCleanupTargetStatuses:     []schedulingprofile.RouteHealthStatus{schedulingprofile.RouteUnhealthy, schedulingprofile.RouteDegraded},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.GlobalSearch(e.admin, schedulingprofile.SearchInput{})
	if err != nil {
		t.Fatalf("GlobalSearch() = %v", err)
	}
	for _, got := range res.Items {
		if got.ID == want.ID {
			if !reflect.DeepEqual(got, want) {
				t.Errorf("search row = %+v, want the Get result %+v", got, want)
			}
			return
		}
	}
	t.Fatalf("the created profile is not in %d search results", len(res.Items))
}
