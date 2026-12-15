package appconfigstore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	appconfigstore "github.com/lablup/backend.ai/internal/store/api/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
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

type env struct {
	defs      *appconfigstore.DefinitionStore
	allow     *appconfigstore.AllowListStore
	fragments *appconfigstore.FragmentStore
	pool      *pgxpool.Pool
	admin     context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	deps := appconfigstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: dropAudit{}, Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: dropWake{},
	}
	defs, err := appconfigstore.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	allow, err := appconfigstore.NewAllowList(deps)
	if err != nil {
		t.Fatal(err)
	}
	fragments, err := appconfigstore.NewFragment(deps)
	if err != nil {
		t.Fatal(err)
	}
	return &env{defs: defs, allow: allow, fragments: fragments, pool: pool, admin: userCtx(rbac.Superadmin)}
}

// publicFragment makes a definition, its public allow list item and a public fragment.
func (e *env) publicFragment(t *testing.T, name, settings string) appconfig.Fragment {
	t.Helper()
	def, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: def.ID, ScopeType: appconfig.ScopePublic}); err != nil {
		t.Fatal(err)
	}
	f, err := e.fragments.Create(e.admin, appconfig.FragmentCreateInput{DefinitionID: &def.ID, Settings: []byte(settings)})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestUpdateKeepsTheKeysOfAnotherUpdate(t *testing.T) {
	e := newEnv(t)
	f := e.publicFragment(t, "ui", `{"a":1,"b":2}`)
	if _, err := e.fragments.Update(e.admin, f.ID, appconfig.FragmentUpdateInput{Set: []byte(`{"c":3}`)}); err != nil {
		t.Fatal(err)
	}
	got, err := e.fragments.Update(e.admin, f.ID, appconfig.FragmentUpdateInput{Set: []byte(`{"d":4}`), Unset: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]int
	if err := json.Unmarshal(got.Settings, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 3 || m["b"] != 2 || m["c"] != 3 || m["d"] != 4 {
		t.Fatalf("settings = %s, want b, c and d", got.Settings)
	}
}

func TestPurgeLeavesNoFragmentAndNoNode(t *testing.T) {
	e := newEnv(t)
	f := e.publicFragment(t, "ui", `{}`)
	if _, err := e.fragments.Purge(e.admin, f.ID); err != nil {
		t.Fatal(err)
	}
	var rows, nodes int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM app_config_fragments WHERE id = $1`, f.ID.UUID()).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, f.ID.UUID()).Scan(&nodes); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || nodes != 0 {
		t.Fatalf("after the purge: %d fragment rows and %d nodes, want none", rows, nodes)
	}
}

func TestCreateWithoutAllowListItemIsInvalid(t *testing.T) {
	e := newEnv(t)
	def, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "ui"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.fragments.Create(e.admin, appconfig.FragmentCreateInput{DefinitionID: &def.ID, Settings: []byte(`{}`)}); err == nil {
		t.Fatal("create without an allow list item succeeded")
	}
}

func TestCreateWithUnknownDefinitionNameIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	name := "no-such-definition"
	_, err := e.fragments.Create(e.admin, appconfig.FragmentCreateInput{Name: &name, Settings: []byte(`{}`)})
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("create by an unknown name = %v, want InvalidInput", err)
	}
}

func TestAllowListCreateWithUnknownDefinitionIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	id := entity.NewID[entity.AppConfigDefinitionKind](uuid.Must(uuid.NewV7()))
	_, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: id, ScopeType: appconfig.ScopePublic})
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("create for an unknown definition = %v, want InvalidInput", err)
	}
}

func TestMergedReadLeavesOutTheFragmentOfAnotherUser(t *testing.T) {
	e := newEnv(t)
	e.publicFragment(t, "ui", `{"a":1}`)
	res, err := e.fragments.ReadMerged(userCtx(rbac.Superadmin), []string{"ui", "none"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || string(res[0].Settings) != `{"a":1}` || string(res[1].Settings) != `{}` {
		t.Fatalf("ReadMerged = %+v, want the public fragment and {}", res)
	}
}

func TestReadPublicNeedsNoActorAndReadsPublicFragmentsOnly(t *testing.T) {
	e := newEnv(t)
	e.publicFragment(t, "ui", `{"a":1}`)
	res, err := e.fragments.ReadPublic(context.Background(), []string{"ui", "none"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || string(res[0].Settings) != `{"a":1}` || string(res[1].Settings) != `{}` {
		t.Fatalf("ReadPublic = %+v, want the public fragment and {}", res)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	e.publicFragment(t, "ui", `{}`)
	dspec, dorders := appconfigstore.DefinitionSpecOf(e.defs)
	searchtest.CheckOrderIndexes(t, e.pool, dspec, dorders)
	aspec, aorders := appconfigstore.AllowListSpecOf(e.allow)
	searchtest.CheckOrderIndexes(t, e.pool, aspec, aorders)
	fspec, forders := appconfigstore.FragmentSpecOf(e.fragments)
	searchtest.CheckOrderIndexes(t, e.pool, fspec, forders)
}
