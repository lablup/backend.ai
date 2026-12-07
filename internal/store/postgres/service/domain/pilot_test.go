package domainstore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

func TestCreateIsCreatedInTheGlobalScope(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "team")

	const node = `(SELECT id FROM virtual_entities WHERE entity_type = 'domain' AND entity_id = $1)`
	const global = `(SELECT v.id FROM virtual_entities v JOIN global_entities g ON g.id = v.entity_id WHERE v.entity_type = 'global' AND g.name = 'global')`
	if n := e.count(t, `SELECT count(*) FROM entity_memberships WHERE virtual_entity_id = `+global+` AND member_entity_id = `+node+` AND NOT capped`, d.ID.UUID()); n != 1 {
		t.Errorf("own edges from the global scope = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM scope_bindings WHERE scope_entity_id = `+global+` AND virtual_entity_id = `+node+` AND permission_cap IS NULL`, d.ID.UUID()); n != 1 {
		t.Errorf("govern edges from the global scope = %d, want 1", n)
	}
}

func TestEveryShapeRecordsItsAuditKind(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "a")
	other := e.create(t, "b")
	if _, err := e.store.Update(e.admin, d.ID, domain.UpdateInput{Description: patch.Set("x")}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.SoftDelete(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.PartialBulkSoftDelete(e.admin, []entity.DomainID{other.ID}); err != nil {
		t.Fatal(err)
	}
	// A read records nothing.
	if _, err := e.store.Get(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.AdminSearch(e.admin, domain.SearchInput{}); err != nil {
		t.Fatal(err)
	}

	type shape struct{ action, kind string }
	var got []shape
	for _, a := range e.audits(t) {
		got = append(got, shape{a.action, a.kind})
	}
	want := []shape{
		{"create_domain", "global"},
		{"create_domain", "global"},
		{"update_domain", "single_entity"},
		{"delete_domain", "single_entity"},
		{"partial_bulk_delete_domains", "bulk"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("audit entries = %v, want %v", got, want)
	}
}

// tail returns a short random string.
func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// userCtx makes a user of the users table and returns the context of a request of it. A
// write position is recorded only for a user that exists.
func (e *env) userCtx(t *testing.T, role rbac.SystemRole) (context.Context, entity.UserID) {
	t.Helper()
	d := e.create(t, "home-"+tail())
	var id uuid.UUID
	name := "u" + tail()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	err := e.pool.QueryRow(t.Context(), `INSERT INTO users (username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
		VALUES ($1::text, $1::text||'@example.com', 'active', $2::text, $3, 'user', $1::text, false) RETURNING uuid`, name, string(d.Name), d.ID.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](id)
	ctx := requestctx.WithRequestID(t.Context(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return rbac.WithPrincipal(ctx, rbac.Principal{UserID: user, Role: role}), user
}

func (e *env) positions(t *testing.T, user entity.UserID) (userLSN, permissionLSN string) {
	t.Helper()
	err := e.pool.QueryRow(t.Context(), `SELECT COALESCE((SELECT lsn FROM user_write_positions WHERE user_id = $1), '0/0'::pg_lsn)::text,
		(SELECT lsn FROM permission_write_position)::text`, user).Scan(&userLSN, &permissionLSN)
	if err != nil {
		t.Fatal(err)
	}
	return userLSN, permissionLSN
}

// after reports whether the position a is later than b.
func (e *env) after(t *testing.T, a, b string) bool {
	t.Helper()
	var later bool
	if err := e.pool.QueryRow(t.Context(), `SELECT $1::pg_lsn > $2::pg_lsn`, a, b).Scan(&later); err != nil {
		t.Fatal(err)
	}
	return later
}

func TestAWriteRecordsTheWritePositionOfTheUser(t *testing.T) {
	e := newEnv(t)
	ctx, user := e.userCtx(t, rbac.Superadmin)
	if u, p := e.positions(t, user); u != "0/0" || p != "0/0" {
		t.Fatalf("positions before = %s, %s", u, p)
	}

	d, err := e.store.Create(ctx, domain.CreateInput{Name: "written"})
	if err != nil {
		t.Fatal(err)
	}
	afterCreate, permission := e.positions(t, user)
	if afterCreate == "0/0" {
		t.Error("a create left no user position")
	}
	if permission != "0/0" {
		t.Errorf("permission position = %s after a create, want it unchanged (BEP-1094)", permission)
	}

	if _, err := e.store.Update(ctx, d.ID, domain.UpdateInput{Description: patch.Set("x")}); err != nil {
		t.Fatal(err)
	}
	afterUpdate, _ := e.positions(t, user)
	if !e.after(t, afterUpdate, afterCreate) {
		t.Errorf("an update left the user position at %s, want a position after %s", afterUpdate, afterCreate)
	}
	if _, err := e.store.SoftDelete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, p := e.positions(t, user); p != "0/0" {
		t.Errorf("permission position = %s after the domain writes, want unchanged", p)
	}

	// A refusal and a read move nothing.
	before, _ := e.positions(t, user)
	if _, err := e.store.Get(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if after, _ := e.positions(t, user); after != before {
		t.Errorf("a read moved the user position %s -> %s", before, after)
	}
}

func TestLookupName(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "alpha"), e.create(t, "beta")

	got, err := e.store.LookupName(e.admin, "alpha")
	if err != nil || got != a.ID {
		t.Fatalf("LookupName(alpha) = %v, %v; want %v", got, err, a.ID)
	}
	_, err = e.store.LookupName(e.admin, "missing")
	wantCode(t, err, "domain_read_not-found")
	_, err = e.store.LookupName(e.user, "missing")
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.LookupName(e.user, "alpha")
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.LookupName(t.Context(), "alpha")
	wantCode(t, err, "domain_read_unauthorized")

	res, err := e.store.LookupNames(e.admin, []entity.DomainName{"beta", "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Resolved{{Name: "beta", ID: b.ID}, {Name: "alpha", ID: a.ID}}
	if !slices.Equal(res, want) {
		t.Errorf("LookupNames = %v, want %v", res, want)
	}
	_, err = e.store.LookupNames(e.admin, []entity.DomainName{"alpha", "missing"})
	wantCode(t, err, "domain_read_not-found")
	_, err = e.store.LookupNames(e.user, []entity.DomainName{"alpha", "beta"})
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.LookupNames(e.admin, nil)
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.LookupNames(e.admin, []entity.DomainName{"alpha", "alpha"})
	wantCode(t, err, "domain_read_bad-request")
	if n := len(e.audits(t)); n != 2 {
		t.Errorf("audit entries = %d, want only the two creates: a lookup records none", n)
	}
}

func TestBulkGet(t *testing.T) {
	e := newEnv(t)
	ready, deleted := e.create(t, "ready"), e.create(t, "deleted")
	e.setDesired(t, deleted.ID, lifecycle.DesiredDeleted)
	missing := newID()

	res, err := e.store.BulkGet(e.admin, []entity.DomainID{ready.ID, missing, deleted.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := successIDs(res); !slices.Equal(got, []entity.DomainID{ready.ID, deleted.ID}) {
		t.Errorf("successes = %v", got)
	}
	if codes := failureCodes(t, res); len(codes) != 1 || codes[missing] != "domain_read_not-found" {
		t.Errorf("failures = %v", codes)
	}

	res, err = e.store.BulkGet(e.user, []entity.DomainID{ready.ID})
	if err != nil {
		t.Fatal(err)
	}
	if codes := failureCodes(t, res); len(res.Successes) != 0 || codes[ready.ID] != "domain_read_forbidden" {
		t.Errorf("a user without the bit: %+v, %v", res.Successes, codes)
	}

	_, err = e.store.BulkGet(e.admin, nil)
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.BulkGet(t.Context(), []entity.DomainID{ready.ID})
	wantCode(t, err, "domain_read_unauthorized")
}

func TestHistory(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "tracked")
	for _, step := range []func(context.Context, entity.DomainID) (domain.Domain, error){e.store.SoftDelete, e.store.Restore, e.store.SoftDelete} {
		if _, err := step(e.admin, d.ID); err != nil {
			t.Fatal(err)
		}
	}

	got, err := e.store.History(e.admin, d.ID, query.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 3 || len(got.Items) != 3 || got.HasNext || got.HasPrevious {
		t.Fatalf("history = %+v", got)
	}
	var tos []string
	for _, h := range got.Items {
		tos = append(tos, h.ToState)
		if h.Category != "request" || h.Result != "success" || h.ActorType == nil || *h.ActorType != "user" || h.ActorID == nil {
			t.Errorf("entry = %+v", h)
		}
	}
	if !slices.Equal(tos, []string{"deleted", "ready", "deleted"}) {
		t.Errorf("states, newest first = %v", tos)
	}

	page, err := e.store.History(e.admin, d.ID, query.Page{Limit: new(2), Offset: new(1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Total != 3 || page.HasNext || !page.HasPrevious {
		t.Errorf("page = %+v", page)
	}
	first, err := e.store.History(e.admin, d.ID, query.Page{Limit: new(1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 1 || !first.HasNext || first.HasPrevious {
		t.Errorf("first page = %+v", first)
	}

	_, err = e.store.History(e.admin, d.ID, query.Page{Limit: new(lifecycle.MaxHistoryLimit + 1)})
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.History(e.admin, d.ID, query.Page{Offset: new(-1)})
	wantCode(t, err, "domain_read_bad-request")
	_, err = e.store.History(e.user, d.ID, query.Page{})
	wantCode(t, err, "domain_read_forbidden")
	empty, err := e.store.History(e.admin, newID(), query.Page{})
	if err != nil || empty.Total != 0 || len(empty.Items) != 0 {
		t.Errorf("history of an unknown domain = %+v, %v", empty, err)
	}
}

// readLocationEnv has a primary that holds the domain "primary-only" and a standby on
// another database that holds "standby-only", so a read shows which server it ran on.
type locations struct {
	*env
	onPrimary, onStandby domain.Domain
}

func readLocationEnv(t *testing.T) locations {
	t.Helper()
	standbyEnv := newEnv(t)
	onStandby := standbyEnv.create(t, "standby-only")
	if _, err := standbyEnv.store.SoftDelete(standbyEnv.admin, onStandby.ID); err != nil {
		t.Fatal(err)
	}
	e := newEnvWith(t, standbyEnv.pool)
	return locations{env: e, onPrimary: e.create(t, "primary-only"), onStandby: onStandby}
}

func atPositions(ctx context.Context, user, permission uint64) context.Context {
	return requestctx.WithWritePositions(ctx, requestctx.WritePositions{User: user, Permission: permission})
}

func TestEachReadUsesItsDeclaredReadTarget(t *testing.T) {
	e := readLocationEnv(t)
	onPrimary, onStandby := e.onPrimary, e.onStandby
	covered := atPositions(e.admin, 100, 100)

	searched := func(ctx context.Context) []string {
		res, err := e.store.AdminSearch(ctx, domain.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		return names(res.Items)
	}
	history := func(ctx context.Context, id entity.DomainID) int {
		res, err := e.store.History(ctx, id, query.Page{})
		if err != nil {
			t.Fatal(err)
		}
		return res.Total
	}

	t.Run("search is a standby read", func(t *testing.T) {
		if got := searched(covered); !slices.Equal(got, []string{"standby-only"}) {
			t.Errorf("search on a covering standby = %v, want the standby", got)
		}
		if got := searched(atPositions(e.admin, 101, 100)); !slices.Equal(got, []string{"primary-only"}) {
			t.Errorf("search behind the user position = %v, want the primary", got)
		}
		if got := searched(atPositions(e.admin, 100, 101)); !slices.Equal(got, []string{"primary-only"}) {
			t.Errorf("search behind the permission position = %v, want the primary", got)
		}
		if got := searched(e.admin); !slices.Equal(got, []string{"primary-only"}) {
			t.Errorf("search with no positions = %v, want the primary", got)
		}
	})
	t.Run("history is a standby read that checks only the permission position", func(t *testing.T) {
		if _, err := e.store.SoftDelete(e.admin, onPrimary.ID); err != nil {
			t.Fatal(err)
		}
		if got := history(covered, onPrimary.ID); got != 0 {
			t.Errorf("history on the standby = %d, want 0: the standby has no row of this domain", got)
		}
		if got := history(atPositions(e.admin, 9999, 100), onPrimary.ID); got != 0 {
			t.Errorf("history ahead of the user position = %d, want the standby (0)", got)
		}
		if got := history(atPositions(e.admin, 100, 101), onPrimary.ID); got != 1 {
			t.Errorf("history behind the permission position = %d, want the primary (1)", got)
		}
		if got := history(e.admin, onPrimary.ID); got != 1 {
			t.Errorf("history with no positions = %d, want the primary (1)", got)
		}
	})
	t.Run("get, bulk get and lookup read the primary", func(t *testing.T) {
		if _, err := e.store.Get(covered, onPrimary.ID); err != nil {
			t.Errorf("Get of a primary domain: %v", err)
		}
		_, err := e.store.Get(covered, onStandby.ID)
		wantCode(t, err, "domain_read_not-found")
		res, err := e.store.BulkGet(covered, []entity.DomainID{onPrimary.ID, onStandby.ID})
		if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
			t.Errorf("BulkGet = %+v, %v; want only the primary domain", res, err)
		}
		if _, err := e.store.LookupName(covered, "primary-only"); err != nil {
			t.Errorf("LookupName of a primary domain: %v", err)
		}
		_, err = e.store.LookupName(covered, "standby-only")
		if !errors.Is(err, errcode.NotFound) {
			t.Errorf("LookupName of a standby domain = %v, want not found", err)
		}
	})
}
