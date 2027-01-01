package appconfigstore_test

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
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

// scopedFragment inserts a domain or user fragment of the definition, with the virtual entity
// row of its scope. The create of such a fragment needs the scope in the permission graph, which
// the read under test does not.
func (e *env) scopedFragment(t *testing.T, def entity.AppConfigDefinitionID, typ appconfig.ScopeType, settings string) {
	t.Helper()
	scope := uuid.Must(uuid.NewV7())
	_, err := e.pool.Exec(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, string(typ), scope)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.pool.Exec(t.Context(),
		`INSERT INTO app_config_fragments (definition_id, scope_type, scope_id, settings) VALUES ($1, $2, $3, $4::jsonb)`,
		def.UUID(), string(typ), scope, settings)
	if err != nil {
		t.Fatal(err)
	}
}

func TestScopedSearchOfAScopeWithoutPermissionIsForbidden(t *testing.T) {
	e := newEnv(t)
	e.publicFragment(t, "ui", `{}`)
	ctx := userCtx(rbac.User)
	for _, typ := range []appconfig.ScopeType{appconfig.ScopeDomain, appconfig.ScopeUser} {
		in := appconfig.FragmentScopedSearchInput{Scope: appconfig.FragmentScope{Type: typ, ID: uuid.Must(uuid.NewV7())}}
		_, err := e.fragments.ScopedSearch(ctx, in)
		if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
			t.Fatalf("ScopedSearch of a %s scope without permission = %v, want Forbidden", typ, err)
		}
	}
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
	pub := e.publicFragment(t, "ui", `{"a":1}`)
	for _, scope := range []appconfig.ScopeType{appconfig.ScopeDomain, appconfig.ScopeUser} {
		if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: pub.DefinitionID, ScopeType: scope}); err != nil {
			t.Fatal(err)
		}
	}
	e.scopedFragment(t, pub.DefinitionID, appconfig.ScopeDomain, `{"a":2}`)
	e.scopedFragment(t, pub.DefinitionID, appconfig.ScopeUser, `{"a":3}`)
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

func TestSearchByDefinitionReadsTheItemsOfThatDefinition(t *testing.T) {
	e := newEnv(t)
	mine, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: mine.ID, ScopeType: appconfig.ScopePublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: other.ID, ScopeType: appconfig.ScopePublic}); err != nil {
		t.Fatal(err)
	}
	res, err := e.allow.SearchByDefinition(e.admin, appconfig.AllowListItemDefinitionSearchInput{DefinitionID: mine.ID})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != item.ID || res.Total != 1 {
		t.Fatalf("SearchByDefinition = %+v, %v; want only the item of the definition", res, err)
	}
	if _, err := e.allow.SearchByDefinition(userCtx(rbac.User), appconfig.AllowListItemDefinitionSearchInput{DefinitionID: mine.ID}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("SearchByDefinition without READ of the definition = %v, want Forbidden", err)
	}
}
