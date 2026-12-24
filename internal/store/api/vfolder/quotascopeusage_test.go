package vfolderstore_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// readProject gives the user a role of the project that reads the project and reads and updates
// its vfolders.
func (w world) readProject(t *testing.T, user entity.UserID, p entity.ProjectID) {
	t.Helper()
	seed.NewRole(t, w.pool, seed.Role{Scope: p.Runtime(), Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: project.Type(), Perm: rbac.PermissionRead},
		{On: vfolder.Type(), Perm: rbac.PermissionRead},
		{On: vfolder.Type(), Perm: rbac.PermissionUpdate},
	}})
}

// place puts the vfolder in its project in the permission graph, as a create does.
func (w world) place(t *testing.T, v entity.VFolderID, p entity.ProjectID) {
	t.Helper()
	if err := dbtest.InTx(t, w.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, v.Runtime(), []entity.RuntimeID{p.Runtime()})
	}); err != nil {
		t.Fatal(err)
	}
}

// computed records the computation of the volume as the worker stores it.
func (w world) computed(t *testing.T, volume uuid.UUID) time.Time {
	t.Helper()
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	w.exec(t, `UPDATE storage_volumes SET usage_computed_at = $2 WHERE id = $1`, volume, at)
	return at
}

// used stores the bytes of the quota scope of a project on the volume.
func (w world) used(t *testing.T, volume uuid.UUID, p entity.ProjectID, bytes int64) {
	t.Helper()
	w.exec(t, `INSERT INTO storage_volume_quota_scope_usages (storage_volume_id, quota_scope_id, used_bytes) VALUES ($1, 'project:'||$2::uuid::text, $3)`,
		volume, p.UUID(), bytes)
}

func wantUsage(t *testing.T, name string, got vfolder.VFolder, want vfolder.QuotaScopeUsage) {
	t.Helper()
	if u := got.QuotaScopeUsage; u == nil || u.UsedBytes != want.UsedBytes || !u.ComputedAt.Equal(want.ComputedAt) {
		t.Errorf("%s: usage = %+v, want %+v", name, u, want)
	}
}

func TestQuotaScopeUsageIsForThoseWhoReadTheProject(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, member, recipient := w.addUser(t), w.addUser(t), w.addUser(t)
	ownerID, recipientID := owner.UUID(), recipient.UUID()
	personal := w.addProject(t, "personal", &ownerID)
	recipientProject := w.addProject(t, "personal", &recipientID)
	w.readProject(t, owner, personal)
	w.readProject(t, member, personal)
	v := w.readyVFolder(t, personal, vol)
	at := w.computed(t, vol)
	w.used(t, vol, personal, 42)

	w.place(t, v, personal)
	// The recipient has a share of the vfolder and no permission on the project of the owner.
	w.provisionGlobal(t, recipient.Runtime())
	w.readProject(t, recipient, recipientProject)
	w.share(t, sharing{v: v, recipientProject: recipientProject, sharer: ownerID, recipient: recipientID})

	for name, ctx := range map[string]context.Context{"the owner": userCtx(owner), "a reader of the project": userCtx(member), "a superadmin": w.admin} {
		got, err := s.Get(ctx, v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		wantUsage(t, name, got, vfolder.QuotaScopeUsage{UsedBytes: 42, ComputedAt: at})
	}
	got, err := s.Get(userCtx(recipient), v)
	if err != nil || got.QuotaScopeUsage != nil {
		t.Errorf("the share recipient = %+v, %v, want the vfolder and no usage", got.QuotaScopeUsage, err)
	}
	res, err := s.MySearch(userCtx(recipient), vfolder.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].QuotaScopeUsage != nil {
		t.Errorf("the search of the share recipient = %+v, %v, want one vfolder and no usage", res, err)
	}

	updated, err := s.Update(userCtx(owner), v, vfolder.UpdateInput{Name: patch.Set("renamed-" + suffix())})
	if err != nil {
		t.Fatal(err)
	}
	wantUsage(t, "the answer of an update", updated, vfolder.QuotaScopeUsage{UsedBytes: 42, ComputedAt: at})
	bulk, err := s.BulkGet(userCtx(owner), []entity.VFolderID{v})
	if err != nil || len(bulk.Successes) != 1 {
		t.Fatalf("bulk get = %+v, %v", bulk, err)
	}
	wantUsage(t, "a bulk get", bulk.Successes[0], vfolder.QuotaScopeUsage{UsedBytes: 42, ComputedAt: at})
}

func TestQuotaScopeUsageIsNullUntilItIsComputed(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	v := w.readyVFolder(t, w.project, vol)
	null := func(name string, id entity.VFolderID) {
		t.Helper()
		got, err := s.Get(w.admin, id)
		if err != nil || got.QuotaScopeUsage != nil {
			t.Errorf("%s: usage = %+v, %v, want null", name, got.QuotaScopeUsage, err)
		}
	}

	null("a volume with no computation", v)
	at := w.computed(t, vol)
	null("a quota scope with no row", v)

	var unmanaged uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, default_mount_permission, state)
		VALUES ('v-'||$1::text, $2, '/mnt/x', 'project:'||$2::uuid::text, 'rw', 'ready') RETURNING id`, suffix(), w.project.UUID()).Scan(&unmanaged); err != nil {
		t.Fatal(err)
	}
	w.used(t, vol, w.project, 0)
	null("an unmanaged vfolder", entity.NewID[entity.VFolderKind](unmanaged))

	got, err := s.Get(w.admin, v)
	if err != nil {
		t.Fatal(err)
	}
	wantUsage(t, "zero bytes", got, vfolder.QuotaScopeUsage{UsedBytes: 0, ComputedAt: at})
}

// queryCounter counts the queries of a pool.
type queryCounter struct{ n atomic.Int64 }

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (*queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestSearchGivesEachVFolderItsUsageWithTheSameQueries(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	cfg := pool.Config()
	counter := &queryCounter{}
	cfg.ConnConfig.Tracer = counter
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	s := newStore(t, traced)
	_, first := w.addGroup(t)
	_, second := w.addGroup(t)
	user := w.addUser(t)
	other := w.addProject(t, "general", nil)
	w.readProject(t, user, w.project)
	w.readProject(t, user, other)
	firstAt, secondAt := w.computed(t, first), w.computed(t, second)
	w.used(t, first, w.project, 10)
	w.used(t, second, w.project, 20)
	w.used(t, first, other, 30)

	scope := vfolder.Scope{Projects: []entity.ProjectID{w.project, other}}
	search := func() (map[entity.VFolderID]vfolder.VFolder, int64) {
		t.Helper()
		counter.n.Store(0)
		res, err := s.ScopedSearch(userCtx(user), scope, vfolder.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		n := counter.n.Load()
		out := map[entity.VFolderID]vfolder.VFolder{}
		for _, v := range res.Items {
			out[v.ID] = v
		}
		return out, n
	}

	a := w.readyVFolder(t, w.project, first)
	_, one := search()
	b, c, d := w.readyVFolder(t, w.project, second), w.readyVFolder(t, other, first), w.readyVFolder(t, other, second)
	got, four := search()
	if one != four {
		t.Errorf("%d queries for one vfolder, %d for four", one, four)
	}
	wantUsage(t, "the first volume", got[a], vfolder.QuotaScopeUsage{UsedBytes: 10, ComputedAt: firstAt})
	wantUsage(t, "the second volume", got[b], vfolder.QuotaScopeUsage{UsedBytes: 20, ComputedAt: secondAt})
	wantUsage(t, "another project", got[c], vfolder.QuotaScopeUsage{UsedBytes: 30, ComputedAt: firstAt})
	if u := got[d].QuotaScopeUsage; u != nil {
		t.Errorf("a quota scope with no row: usage = %+v, want null", u)
	}
}
