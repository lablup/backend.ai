package schedulingprofilestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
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
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     dropAudit{},
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    dropWake{},
		Kinds:     kinds,
		Lists:     listsNone{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func str(s string) *string { return &s }

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	enabled := true
	v, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "p1", Changes: schedulingprofile.Changes{
		Scheduler:  str("drf"),
		Preemption: schedulingprofile.PreemptionChanges{Enabled: &enabled},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, v.ID)
	if err != nil || got.Scheduler != "drf" || !got.Preemption.Enabled || got.AgentSelector != schedulingprofile.DefaultAgentSelector {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
}

func TestCreateWithAnUnregisteredSchedulerIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "p", Changes: schedulingprofile.Changes{Scheduler: str("nope")}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
}

func TestWritesNeedTheGlobalPermission(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, schedulingprofile.CreateInput{Name: "by-user"}); err == nil {
		t.Error("a user with no permission cannot create")
	}
	v, err := e.store.Create(e.admin, schedulingprofile.CreateInput{Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.user, v.ID, schedulingprofile.UpdateInput{Name: str("x")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
	if _, err := e.store.GlobalSearch(e.user, schedulingprofile.SearchInput{}); err == nil {
		t.Error("a user with no permission cannot search")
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

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	e := newEnv(t)
	spec, orders := schedulingprofilestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}
