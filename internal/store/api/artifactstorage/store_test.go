package artifactstoragestore_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactstoragestore "github.com/lablup/backend.ai/internal/store/api/artifactstorage"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// dropAudit keeps the targets of the entries it records.
type dropAudit struct {
	targets *[]entity.RuntimeID
	mu      sync.Mutex
	results []audit.Result
}

func (d *dropAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.results = append(d.results, e.Result)
	if d.targets != nil {
		*d.targets = e.Targets
	}
	return nil
}

// last is the result of the last entry recorded.
func (d *dropAudit) last() audit.Result {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.results[len(d.results)-1]
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	store       *artifactstoragestore.Store
	pool        *pgxpool.Pool
	audit       *dropAudit
	admin, user context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	return newEnvWith(t, rbacstore.NewReader())
}

// grants is a PermissionReader that gives each entity the bits in owned and no scope any.
type grants struct {
	owned map[entity.RuntimeID]rbac.Permission
}

func (g *grants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = g.owned[id]
	}
	return out, nil
}

func (*grants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes)), nil
}

func newEnvWith(t *testing.T, reader rbacstore.PermissionReader) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	rec := &dropAudit{}
	store, err := artifactstoragestore.New(artifactstoragestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(reader, singletons), Audit: rec, Positions: writepos.New()},
		Graph:    graph.New(),
		Registry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, audit: rec, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func objectInput(name string) artifactstorage.CreateInput {
	return artifactstorage.CreateInput{
		Name: name, Type: string(artifactstorage.ObjectStorage), StorageProxyName: "proxy",
		Settings: json.RawMessage(`{"endpoint":"https://s3.example.com","region":"us-east-1"}`),
	}
}

func vfsInput(name string) artifactstorage.CreateInput {
	return artifactstorage.CreateInput{
		Name: name, Type: string(artifactstorage.VFSStorage), StorageProxyName: "proxy",
		Settings: json.RawMessage(`{"base_path":"/data/models"}`),
	}
}

func TestCreateAndSearchBothTypes(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	obj, err := s.Create(admin, objectInput("object"))
	if err != nil {
		t.Fatal(err)
	}
	vfs, err := s.Create(admin, vfsInput("vfs"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.GlobalSearch(admin, artifactstorage.SearchInput{})
	if err != nil || res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("GlobalSearch() = %+v, %v", res, err)
	}
	for _, v := range res.Items {
		if v.ID != obj.ID && v.ID != vfs.ID {
			t.Errorf("unexpected storage %v", v.ID)
		}
		if strings.Contains(strings.ToLower(string(v.Settings.JSON())), "secret") {
			t.Errorf("settings %s hold a secret value", v.Settings.JSON())
		}
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	if _, err := s.Create(admin, objectInput("taken")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(admin, objectInput("taken")); err == nil {
		t.Error("a name another storage has is a conflict")
	}
	bad := objectInput("bad-settings")
	bad.Settings = json.RawMessage(`{"endpoint":"ftp://x"}`)
	if _, err := s.Create(admin, bad); err == nil {
		t.Error("invalid settings are invalid input")
	}
	unknown := objectInput("unknown-type")
	unknown.Type = "tape"
	if _, err := s.Create(admin, unknown); err == nil {
		t.Error("an unknown type is invalid input")
	}
	if _, err := s.Create(user, objectInput("by-user")); err == nil {
		t.Error("a user with no permission cannot create")
	}
	missing := objectInput("missing-credential")
	id := entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))
	missing.CredentialID = &id
	if _, err := s.Create(admin, missing); err == nil {
		t.Error("a credential that does not exist is invalid input")
	}
	withCred := vfsInput("vfs-with-credential")
	withCred.CredentialID = &id
	if _, err := s.Create(admin, withCred); err == nil {
		t.Error("a vfs storage takes no credential")
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	v, err := s.Create(admin, objectInput("before"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(admin, v.ID, artifactstorage.UpdateInput{
		Name:     patch.Set("after"),
		Settings: patch.Set(json.RawMessage(`{"endpoint":"https://other.example.com"}`)),
	})
	if err != nil || got.Name != "after" || !strings.Contains(string(got.Settings.JSON()), "other.example.com") {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if _, err := s.Update(admin, v.ID, artifactstorage.UpdateInput{Settings: patch.Set(json.RawMessage(`{"endpoint":"x"}`))}); err == nil {
		t.Error("invalid settings are invalid input")
	}
	if _, err := s.Update(user, v.ID, artifactstorage.UpdateInput{Name: patch.Set("by-user")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
}

func TestDefaultStorageIsOne(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	in := objectInput("first")
	in.IsDefault = true
	first, err := s.Create(admin, in)
	if err != nil || !first.IsDefault {
		t.Fatalf("Create(is_default) = %+v, %v", first, err)
	}
	second, err := s.Create(admin, objectInput("second"))
	if err != nil || second.IsDefault {
		t.Fatalf("Create() = %+v, %v, want not default", second, err)
	}
	if _, err := s.Update(admin, second.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "second" {
		t.Errorf("default storages = %v, want [second]", got)
	}
	third := objectInput("third")
	third.IsDefault = true
	if _, err := s.Create(admin, third); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "third" {
		t.Errorf("default storages = %v, want [third]", got)
	}
	got, err := s.Update(admin, first.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(false)})
	if err != nil || got.IsDefault {
		t.Fatalf("Update(is_default=false) = %+v, %v", got, err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "third" {
		t.Errorf("clearing a storage that is not the default changed the default: %v", got)
	}
	if _, err := s.Update(admin, first.ID, artifactstorage.UpdateInput{IsDefault: patch.Null[bool]()}); err == nil {
		t.Error("a null is_default is invalid input")
	}
}

func TestAuditNamesTheStorageThatLostTheDefault(t *testing.T) {
	e := newEnv(t)
	var targets []entity.RuntimeID
	e.audit.targets = &targets
	in := objectInput("old")
	in.IsDefault = true
	old, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.store.Create(e.admin, objectInput("new"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, next.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(targets, old.ID.Runtime()) || !slices.Contains(targets, next.ID.Runtime()) {
		t.Errorf("audit targets = %v, want both %v and %v", targets, old.ID, next.ID)
	}
}

func TestBulkAuditNamesTheStorageThatLostTheDefault(t *testing.T) {
	e := newEnv(t)
	var targets []entity.RuntimeID
	e.audit.targets = &targets
	in := objectInput("old")
	in.IsDefault = true
	old, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.store.Create(e.admin, objectInput("new"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []artifactstorage.UpdateItem{{ID: next.ID, Input: artifactstorage.UpdateInput{IsDefault: patch.Set(true)}}})
	if err != nil || len(res.Successes) != 1 {
		t.Fatalf("PartialBulkUpdate() = %+v, %v", res, err)
	}
	if !slices.Contains(targets, old.ID.Runtime()) || !slices.Contains(targets, next.ID.Runtime()) {
		t.Errorf("audit targets = %v, want both %v and %v", targets, old.ID, next.ID)
	}
}

// TestBulkUpdateWaitsForTheDefaultLockBeforeAnyRowLock holds the lock of the default mark in
// one transaction, starts a bulk update whose first item touches a row and whose second sets
// the mark, and then locks that row from the holder, as a single update that clears the former
// default does. The bulk update waits for the lock without holding the row, so the holder gets
// the row and no deadlock follows.
func TestBulkUpdateWaitsForTheDefaultLockBeforeAnyRowLock(t *testing.T) {
	e := newEnv(t)
	in := objectInput("current")
	in.IsDefault = true
	current, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.store.Create(e.admin, objectInput("other"))
	if err != nil {
		t.Fatal(err)
	}
	// The key is the ASCII of "artstdef".
	const key int64 = 0x6172747374646566
	holder, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := holder.Exec(t.Context(), `SELECT pg_advisory_xact_lock($1)`, key); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		res, err := e.store.PartialBulkUpdate(e.admin, []artifactstorage.UpdateItem{
			{ID: current.ID, Input: artifactstorage.UpdateInput{Name: patch.Set("current")}},
			{ID: other.ID, Input: artifactstorage.UpdateInput{IsDefault: patch.Set(true)}},
		})
		if err == nil && len(res.Failed) != 0 {
			err = fmt.Errorf("failed items: %+v", res.Failed)
		}
		done <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the bulk update never waited for the lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := holder.Exec(t.Context(), `SELECT 1 FROM artifact_storages WHERE id = $1 FOR UPDATE`, current.ID.UUID()); err != nil {
		t.Fatalf("locking the row the bulk update touched first = %v", err)
	}
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "other" {
		t.Errorf("default storages = %v, want [other]", got)
	}
}

func TestSetDefaultNeedsTheGlobalPermission(t *testing.T) {
	g := &grants{owned: map[entity.RuntimeID]rbac.Permission{}}
	e := newEnvWith(t, g)
	first := objectInput("first")
	first.IsDefault = true
	if _, err := e.store.Create(e.admin, first); err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, objectInput("second"))
	if err != nil {
		t.Fatal(err)
	}
	g.owned[b.ID.Runtime()] = rbac.PermissionUpdate
	if _, err := e.store.Update(e.user, b.ID, artifactstorage.UpdateInput{Name: patch.Set("renamed")}); err != nil {
		t.Fatalf("Update(name) with the update permission = %v", err)
	}
	_, err = e.store.Update(e.user, b.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(true)})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Forbidden {
		t.Errorf("Update(is_default) kind = %v, %v, want Forbidden", k, err)
	}
	if got := e.audit.last(); got != audit.Refused {
		t.Errorf("audit result of the refused update = %v, want Refused", got)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "first" {
		t.Errorf("default storages = %v, want [first]", got)
	}
	if _, err := e.store.Update(e.admin, b.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "renamed" {
		t.Errorf("default storages = %v, want [renamed]", got)
	}
}

func TestBulkUpdateOfDefaultNeedsTheGlobalPermission(t *testing.T) {
	for _, mark := range []bool{true, false} {
		t.Run(fmt.Sprintf("is_default=%t", mark), func(t *testing.T) {
			g := &grants{owned: map[entity.RuntimeID]rbac.Permission{}}
			e := newEnvWith(t, g)
			first := objectInput("first")
			first.IsDefault = true
			a, err := e.store.Create(e.admin, first)
			if err != nil {
				t.Fatal(err)
			}
			b, err := e.store.Create(e.admin, objectInput("second"))
			if err != nil {
				t.Fatal(err)
			}
			g.owned[a.ID.Runtime()] = rbac.PermissionUpdate
			g.owned[b.ID.Runtime()] = rbac.PermissionUpdate
			marked := a.ID
			plain := b.ID
			if mark {
				marked, plain = b.ID, a.ID
			}
			before := len(e.audit.results)
			res, err := e.store.PartialBulkUpdate(e.user, []artifactstorage.UpdateItem{
				{ID: marked, Input: artifactstorage.UpdateInput{IsDefault: patch.Set(mark)}},
				{ID: plain, Input: artifactstorage.UpdateInput{Name: patch.Set("renamed")}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Successes) != 1 || res.Successes[0].ID != plain || res.Successes[0].Name != "renamed" {
				t.Errorf("successes = %+v, want the renamed %v", res.Successes, plain)
			}
			if len(res.Failed) != 1 || res.Failed[0].ID != marked {
				t.Fatalf("failed = %+v, want %v", res.Failed, marked)
			}
			if k, ok := errcode.KindOf(res.Failed[0].Err); !ok || k != errcode.Forbidden {
				t.Errorf("failure kind = %v, %v, want Forbidden", k, res.Failed[0].Err)
			}
			if got, want := e.audit.results[before:], []audit.Result{audit.Refused, audit.Succeeded}; !slices.Equal(got, want) {
				t.Errorf("audit results = %v, want %v", got, want)
			}
			if got, err := e.store.Get(e.admin, a.ID); err != nil || !got.IsDefault {
				t.Errorf("after the refusal the default = %+v, %v, want unchanged", got, err)
			}
		})
	}
}

func TestBulkUpdateKeepsTheRequestOrder(t *testing.T) {
	e := newEnv(t)
	a, err := e.store.Create(e.admin, objectInput("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, objectInput("b"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []artifactstorage.UpdateItem{
		{ID: b.ID, Input: artifactstorage.UpdateInput{IsDefault: patch.Set(true)}},
		{ID: a.ID, Input: artifactstorage.UpdateInput{Name: patch.Set("renamed")}},
	})
	if err != nil || len(res.Successes) != 2 || res.Successes[0].ID != b.ID || res.Successes[1].ID != a.ID {
		t.Errorf("PartialBulkUpdate() = %+v, %v, want %v then %v", res, err, b.ID, a.ID)
	}
}

func TestBulkUpdateReturnsTheFormerDefaultWithoutTheMark(t *testing.T) {
	e := newEnv(t)
	in := objectInput("former")
	in.IsDefault = true
	former, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.store.Create(e.admin, objectInput("next"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []artifactstorage.UpdateItem{
		{ID: next.ID, Input: artifactstorage.UpdateInput{IsDefault: patch.Set(true)}},
		{ID: former.ID, Input: artifactstorage.UpdateInput{Name: patch.Set("renamed")}},
	})
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("PartialBulkUpdate() = %+v, %v", res, err)
	}
	if !res.Successes[0].IsDefault || res.Successes[1].IsDefault {
		t.Errorf("is_default = %t, %t, want true, false", res.Successes[0].IsDefault, res.Successes[1].IsDefault)
	}
}

func TestBulkUpdateSetsAtMostOneDefault(t *testing.T) {
	e := newEnv(t)
	a, err := e.store.Create(e.admin, objectInput("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, objectInput("b"))
	if err != nil {
		t.Fatal(err)
	}
	set := artifactstorage.UpdateInput{IsDefault: patch.Set(true)}
	_, err = e.store.PartialBulkUpdate(e.admin, []artifactstorage.UpdateItem{{ID: a.ID, Input: set}, {ID: b.ID, Input: set}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("PartialBulkUpdate() kind = %v, %v, want InvalidInput", k, err)
	}
	if got := e.defaults(t); len(got) != 0 {
		t.Errorf("default storages = %v, want none", got)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []artifactstorage.UpdateItem{{ID: a.ID, Input: set}, {ID: b.ID, Input: artifactstorage.UpdateInput{IsDefault: patch.Set(false)}}})
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("PartialBulkUpdate() = %+v, %v", res, err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "a" {
		t.Errorf("default storages = %v, want [a]", got)
	}
}

func TestConcurrentDefaultUpdatesLeaveOne(t *testing.T) {
	e := newEnv(t)
	const rounds, writers = 5, 4
	ids := make([]entity.ArtifactStorageID, writers)
	for i := range ids {
		v, err := e.store.Create(e.admin, objectInput(fmt.Sprintf("s%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = v.ID
	}
	for range rounds {
		errs := make(chan error, writers)
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := e.store.Update(e.admin, id, artifactstorage.UpdateInput{IsDefault: patch.Set(true)})
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent Update(is_default) = %v", err)
			}
		}
		if got := e.defaults(t); len(got) != 1 {
			t.Fatalf("default storages = %v, want one", got)
		}
	}
}

// defaults returns the names of the storages marked as the default.
func (e env) defaults(t *testing.T) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT name FROM artifact_storages WHERE is_default ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPurgeWithNamespacesIsAConflict(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	v, err := s.Create(admin, objectInput("with-namespace"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO storage_namespaces (artifact_storage_id, namespace) VALUES ($1, 'bucket')`, v.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err = s.Purge(admin, v.ID)
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Fatalf("Purge() error = %v, want a conflict", err)
	}
	if want := artifactstorage.HasNamespaces().Error(); err.Error() != want {
		t.Errorf("Purge() error = %q, want %q", err.Error(), want)
	}
	res, err := s.PartialBulkPurge(admin, []entity.ArtifactStorageID{v.ID})
	if err != nil || len(res.Failed) != 1 || len(res.Successes) != 0 {
		t.Errorf("PartialBulkPurge() = %+v, %v; the storage with namespaces fails", res, err)
	}
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM storage_namespaces WHERE artifact_storage_id = $1`, v.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Purge(admin, v.ID); err != nil {
		t.Errorf("a storage with no namespace is purged: %v", err)
	}
	if _, err := s.Get(admin, v.ID); err == nil {
		t.Error("a purged storage is not found")
	}
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	if _, err := s.Create(admin, objectInput("object")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(admin, vfsInput("vfs")); err != nil {
		t.Fatal(err)
	}
	byRegion, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{
		Settings: []entityext.KeyValue{{Key: "region", Value: entityext.StringValue("us-east-1")}},
	}})
	if err != nil || byRegion.Total != 1 || byRegion.Items[0].Name != "object" {
		t.Errorf("filter by region = %+v, %v", byRegion, err)
	}
	if _, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{
		Settings: []entityext.KeyValue{{Key: "base_path", Value: entityext.StringValue("/x")}},
	}}); err == nil {
		t.Error("a key no type declares is invalid input")
	}
	none := false
	empty, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{
		Namespaces: &artifactstorage.NamespaceRelationFilter{Exists: &none},
	}})
	if err != nil || empty.Total != 2 {
		t.Errorf("filter by no namespace = %+v, %v", empty, err)
	}
	def := vfsInput("vfs-default")
	def.IsDefault = true
	if _, err := s.Create(admin, def); err != nil {
		t.Fatal(err)
	}
	yes := true
	byDefault, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{IsDefault: &yes}})
	if err != nil || byDefault.Total != 1 || byDefault.Items[0].Name != "vfs-default" {
		t.Errorf("filter by is_default = %+v, %v", byDefault, err)
	}
}

func TestAggregateByType(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	for _, in := range []artifactstorage.CreateInput{objectInput("o1"), objectInput("o2"), vfsInput("v1")} {
		if _, err := s.Create(admin, in); err != nil {
			t.Fatal(err)
		}
	}
	agg, err := s.GlobalAggregate(admin, artifactstorage.AggregateInput{
		GroupBy: []query.Group[artifactstorage.GroupField]{{Field: artifactstorage.GroupType}},
	})
	if err != nil || agg.Total.Count != 3 || len(agg.Groups) != 2 {
		t.Fatalf("GlobalAggregate() = %+v, %v", agg, err)
	}
}

func TestTypes(t *testing.T) {
	e := newEnv(t)
	list, err := e.store.Types(e.admin)
	if err != nil || len(list) != 2 {
		t.Fatalf("Types() = %+v, %v", list, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := artifactstoragestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
