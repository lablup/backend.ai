package usertokenstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	usertokenstore "github.com/lablup/backend.ai/internal/store/api/usertoken"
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

func newStore(t *testing.T, pool *pgxpool.Pool) *usertokenstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := usertokenstore.New(usertokenstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-token")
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

func issue(t *testing.T, s *usertokenstore.Store, email, name string) (usertoken.Token, string) {
	t.Helper()
	got, err := s.Issue(t.Context(), usertoken.IssueInput{Email: email, Name: name, Kind: usertoken.KindPersonal, Lifetime: 90 * 24 * time.Hour}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return got.Token, got.Plain
}

func TestIssueStoresTheHashAndTheTokenAuthenticates(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ut-issue")
	tok, plain := issue(t, s, "ut-issue@example.com", "ci")
	if tok.UserID != user || tok.Kind != usertoken.KindPersonal || tok.Name != "ci" || tok.RevokedAt != nil || tok.LastUsedAt != nil {
		t.Fatalf("token = %+v", tok)
	}
	if left := tok.ExpiresAt.Sub(tok.CreatedAt); left < 89*24*time.Hour || left > 91*24*time.Hour {
		t.Errorf("lifetime = %s, want 90 days", left)
	}
	p, err := usertoken.Parse(plain)
	if err != nil || p.ID != tok.ID.UUID() {
		t.Fatalf("Parse = %+v, %v", p, err)
	}
	var stored []byte
	if err := pool.QueryRow(t.Context(), `SELECT token_hash FROM user_tokens WHERE id = $1`, tok.ID.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == plain || string(stored) == string(p.Secret) || len(stored) != 32 {
		t.Fatal("the database holds more than the SHA-256 hash of the secret")
	}
	cred, ok, err := s.Lookup(t.Context(), tok.ID)
	if err != nil || !ok {
		t.Fatalf("Lookup = %v, %v", ok, err)
	}
	if cred.UserID != user || cred.UserRole != "user" || !cred.Active {
		t.Errorf("credential = %+v", cred)
	}
	if err := cred.Check(p, time.Now()); err != nil {
		t.Errorf("Check = %v, want the token to authenticate", err)
	}
}

func TestIssueRefusesAnUnknownOrInactiveUserAndABadInput(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	insertUser(t, pool, "ut-inactive")
	exec(t, pool, `UPDATE users SET is_active = false WHERE email = 'ut-inactive@example.com'`)
	in := usertoken.IssueInput{Email: "nobody@example.com", Name: "x", Kind: usertoken.KindPersonal, Lifetime: time.Hour}
	if _, err := s.Issue(t.Context(), in, time.Now()); !errors.Is(err, errcode.NotFound) {
		t.Errorf("unknown user = %v, want NotFound", err)
	}
	in.Email = "ut-inactive@example.com"
	if _, err := s.Issue(t.Context(), in, time.Now()); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("inactive user = %v, want InvalidInput", err)
	}
	in.Lifetime = usertoken.MaxLifetime + time.Hour
	if _, err := s.Issue(t.Context(), in, time.Now()); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a lifetime over a year = %v, want InvalidInput", err)
	}
}

func TestIssueOfAUserDeletedByAnotherTransactionIsNotFound(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	insertUser(t, pool, "ut-deleting")
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `DELETE FROM users WHERE email = 'ut-deleting@example.com'`); err != nil {
		t.Fatal(err)
	}

	in := usertoken.IssueInput{Email: "ut-deleting@example.com", Name: "x", Kind: usertoken.KindPersonal, Lifetime: time.Hour}
	done := make(chan error, 1)
	go func() {
		_, err := s.Issue(t.Context(), in, time.Now())
		done <- err
	}()
	// Issue waits for the row lock of the delete.
	for waiting := 0; waiting == 0; {
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("Issue = %v before the delete committed, want it to wait for the lock", err)
		default:
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Issue = %v, want NotFound", err)
	}
}

func TestIssueRefusesTheNameOfAnActiveToken(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ut-name")
	first, _ := issue(t, s, "ut-name@example.com", "same")
	in := usertoken.IssueInput{Email: "ut-name@example.com", Name: "same", Kind: usertoken.KindPersonal, Lifetime: time.Hour}
	if _, err := s.Issue(t.Context(), in, time.Now()); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("same name = %v, want Conflict", err)
	}
	if _, err := s.Revoke(actorCtx(user, rbac.Superadmin), first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Issue(t.Context(), in, time.Now()); err != nil {
		t.Fatalf("the name of a revoked token = %v, want it free", err)
	}
}

func TestLookupOfAnUnknownRow(t *testing.T) {
	s := newStore(t, dbtest.New(t))
	_, ok, err := s.Lookup(t.Context(), entity.NewFieldID[entity.UserTokenKind](uuid.Must(uuid.NewV7())))
	if err != nil || ok {
		t.Fatalf("Lookup = %v, %v, want no row", ok, err)
	}
}

func TestCredentialOfAnInactiveOrDeletedUserIsNotActive(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	insertUser(t, pool, "ut-active")
	tok, _ := issue(t, s, "ut-active@example.com", "t")
	for name, sql := range map[string]string{
		"inactive": `UPDATE users SET is_active = false WHERE email = 'ut-active@example.com'`,
		"deleted":  `UPDATE users SET is_active = true, state = 'deleted', deleted_at = now() WHERE email = 'ut-active@example.com'`,
	} {
		exec(t, pool, sql)
		cred, ok, err := s.Lookup(t.Context(), tok.ID)
		if err != nil || !ok || cred.Active {
			t.Errorf("%s user: credential = %+v, %v, %v, want a credential that is not active", name, cred, ok, err)
		}
	}
}

func TestTouchRecordsTheLastUseOnceAMinute(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	insertUser(t, pool, "ut-touch")
	tok, _ := issue(t, s, "ut-touch@example.com", "t")
	lastUsed := func() time.Time {
		var v *time.Time
		if err := pool.QueryRow(t.Context(), `SELECT last_used_at FROM user_tokens WHERE id = $1`, tok.ID.UUID()).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v == nil {
			return time.Time{}
		}
		return *v
	}
	if err := s.Touch(t.Context(), tok.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	first := lastUsed()
	if first.IsZero() {
		t.Fatal("the first Touch recorded nothing")
	}
	if err := s.Touch(t.Context(), tok.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := lastUsed(); !got.Equal(first) {
		t.Errorf("a second Touch within a minute moved last_used_at from %s to %s", first, got)
	}
	exec(t, pool, `UPDATE user_tokens SET last_used_at = now() - interval '2 minutes' WHERE id = $1`, tok.ID.UUID())
	if err := s.Touch(t.Context(), tok.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := lastUsed(); time.Since(got) > time.Minute {
		t.Errorf("a Touch after two minutes left last_used_at at %s", got)
	}
}

func TestRevokeEndsTheTokenOnce(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ut-revoke")
	tok, plain := issue(t, s, "ut-revoke@example.com", "t")
	got, err := s.Revoke(actorCtx(user, rbac.Superadmin), tok.ID)
	if err != nil || got.RevokedAt == nil {
		t.Fatalf("Revoke = %+v, %v; want a revoked token", got, err)
	}
	again, err := s.Revoke(actorCtx(user, rbac.Superadmin), tok.ID)
	if err != nil || again.RevokedAt == nil || !again.RevokedAt.Equal(*got.RevokedAt) {
		t.Fatalf("second Revoke = %+v, %v; want the token as it is", again, err)
	}
	cred, _, err := s.Lookup(t.Context(), tok.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := usertoken.Parse(plain)
	if err := cred.Check(p, time.Now()); !errors.Is(err, usertoken.ErrRejected) {
		t.Errorf("Check of a revoked token = %v, want ErrRejected", err)
	}
	if _, err := s.Revoke(actorCtx(user, rbac.Superadmin), entity.NewFieldID[entity.UserTokenKind](uuid.Must(uuid.NewV7()))); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Revoke of an unknown token = %v, want NotFound", err)
	}
}

func TestAUserReachesItsOwnTokensOnly(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "ut-own")
	other := insertUser(t, pool, "ut-other")
	addNode(t, pool, owner)
	addNode(t, pool, other)
	for _, u := range []entity.UserID{owner, other} {
		grantSelf(t, pool, u, rbac.PermissionRead)
		grantSelf(t, pool, u, rbac.PermissionUpdate)
	}
	own, _ := issue(t, s, "ut-own@example.com", "mine")
	theirs, _ := issue(t, s, "ut-other@example.com", "theirs")

	t.Run("my search lists its own tokens", func(t *testing.T) {
		res, err := s.MySearch(actorCtx(owner, rbac.User), usertoken.SearchInput{})
		if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != own.ID {
			t.Fatalf("MySearch = %+v, %v; want only its token", res, err)
		}
	})
	t.Run("another user is refused", func(t *testing.T) {
		if _, err := s.ScopedSearch(actorCtx(owner, rbac.User), usertoken.ScopedSearchInput{UserIDs: []entity.UserID{other}}); err == nil {
			t.Error("ScopedSearch of another user: want a refusal")
		}
		if _, err := s.GlobalSearch(actorCtx(owner, rbac.User), usertoken.SearchInput{}); err == nil {
			t.Error("GlobalSearch: want a refusal")
		}
		if _, err := s.Revoke(actorCtx(owner, rbac.User), theirs.ID); err == nil {
			t.Error("Revoke of another user's token: want a refusal")
		}
	})
	t.Run("the owner revokes its token", func(t *testing.T) {
		got, err := s.Revoke(actorCtx(owner, rbac.User), own.ID)
		if err != nil || got.RevokedAt == nil {
			t.Fatalf("Revoke = %+v, %v", got, err)
		}
	})
	t.Run("a superadmin reads and revokes every token", func(t *testing.T) {
		res, err := s.GlobalSearch(actorCtx(other, rbac.Superadmin), usertoken.SearchInput{})
		if err != nil || res.Total != 2 {
			t.Fatalf("GlobalSearch = %+v, %v; want both tokens", res, err)
		}
		if _, err := s.Revoke(actorCtx(owner, rbac.Superadmin), theirs.ID); err != nil {
			t.Errorf("Revoke by a superadmin = %v", err)
		}
	})
}

func TestSearchFiltersAndOrders(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ut-filter")
	a, _ := issue(t, s, "ut-filter@example.com", "alpha")
	issue(t, s, "ut-filter@example.com", "beta")
	if _, err := s.Revoke(actorCtx(user, rbac.Superadmin), a.ID); err != nil {
		t.Fatal(err)
	}
	ctx := actorCtx(user, rbac.Superadmin)
	name := "alpha"
	res, err := s.GlobalSearch(ctx, usertoken.SearchInput{Filter: usertoken.Filter{Name: &query.StringFilter{Equals: &name}}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != a.ID {
		t.Fatalf("by name = %+v, %v", res.Items, err)
	}
	res, err = s.GlobalSearch(ctx, usertoken.SearchInput{Filter: usertoken.Filter{Kind: &query.EnumFilter[usertoken.Kind]{Equals: ptr(usertoken.KindCLI)}}})
	if err != nil || len(res.Items) != 0 {
		t.Fatalf("by kind cli = %+v, %v; want none", res.Items, err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := usertokenstore.SpecOf(newStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestTokensAreNotReadOnBehalfOfAnotherUser(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "ut-acting")
	issue(t, s, "ut-acting@example.com", "t")
	admin := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	as := requestctx.ActorUser{ID: owner, Role: rbac.User}
	ctx := requestctx.WithActor(actorCtx(owner, rbac.User), requestctx.UserActor(admin, as))
	if _, err := s.ScopedSearch(ctx, usertoken.ScopedSearchInput{UserIDs: []entity.UserID{owner}}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("ScopedSearch as another user = %v, want Forbidden", err)
	}
	if _, err := s.GlobalSearch(ctx, usertoken.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("GlobalSearch as another user = %v, want Forbidden", err)
	}
}

func TestOnlyASuperadminRevokesThePrivilegedTokens(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	root := insertUser(t, pool, "ut-root")
	watcher := insertUser(t, pool, "ut-watcher")
	domainAdmin := insertUser(t, pool, "ut-domain-admin")
	exec(t, pool, `UPDATE users SET role = 'superadmin' WHERE id = $1`, root.UUID())
	exec(t, pool, `UPDATE users SET role = 'monitor' WHERE id = $1`, watcher.UUID())
	rootToken, _ := issue(t, s, "ut-root@example.com", "root")
	watcherToken, _ := issue(t, s, "ut-watcher@example.com", "watcher")
	// The gate lets the domain admin and the monitor update both users: only the role of the owner
	// stops them.
	for _, u := range []entity.UserID{root, watcher, domainAdmin} {
		addNode(t, pool, u)
	}
	for _, target := range []entity.UserID{root, watcher} {
		grantOn(t, pool, domainAdmin, target)
		grantOn(t, pool, watcher, target)
	}

	for name, id := range map[string]entity.UserTokenID{"superadmin": rootToken.ID, "monitor": watcherToken.ID} {
		if _, err := s.Revoke(actorCtx(domainAdmin, rbac.User), id); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("a domain admin revokes the token of a %s: err = %v, want Forbidden", name, err)
		}
	}
	if _, err := s.Revoke(actorCtx(watcher, rbac.Monitor), rootToken.ID); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a monitor revokes the token of a superadmin: err = %v, want Forbidden", err)
	}
	own, err := s.Revoke(actorCtx(watcher, rbac.Monitor), watcherToken.ID)
	if err != nil || own.RevokedAt == nil {
		t.Fatalf("a monitor revokes its own token = %+v, %v; want success", own, err)
	}
	got, err := s.Revoke(actorCtx(root, rbac.Superadmin), rootToken.ID)
	if err != nil || got.RevokedAt == nil {
		t.Fatalf("a superadmin revokes the token of a superadmin = %+v, %v", got, err)
	}
	second, _ := issue(t, s, "ut-watcher@example.com", "watcher-2")
	if got, err := s.Revoke(actorCtx(root, rbac.Superadmin), second.ID); err != nil || got.RevokedAt == nil {
		t.Errorf("a superadmin revokes the token of a monitor = %+v, %v", got, err)
	}
}

// grantOn gives actor a role of the scope of target that updates the user type.
func grantOn(t *testing.T, pool *pgxpool.Pool, actor, target entity.UserID) {
	t.Helper()
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(target.Runtime().Type), target.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(entity.UserKind{}.Type()), int16(rbac.PermissionUpdate))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, actor.UUID(), role)
}

func TestSystemRoleMapsTheRolesOfAUserAndRejectsTheOthers(t *testing.T) {
	s := newStore(t, dbtest.New(t))
	want := map[string]rbac.SystemRole{"superadmin": rbac.Superadmin, "monitor": rbac.Monitor, "user": rbac.User}
	for role, w := range want {
		if got, err := s.SystemRole(role); err != nil || got != w {
			t.Errorf("SystemRole(%q) = %v, %v; want %v", role, got, err, w)
		}
	}
	for _, role := range []string{"stranger", "admin"} {
		if _, err := s.SystemRole(role); err == nil {
			t.Errorf("SystemRole(%q) succeeded, want an error", role)
		}
	}
}

func TestSearchByRevokedAtNotEqualsKeepsTheTokensNotRevoked(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ut-revoked-at")
	a, _ := issue(t, s, "ut-revoked-at@example.com", "alpha")
	b, _ := issue(t, s, "ut-revoked-at@example.com", "beta")
	ctx := actorCtx(user, rbac.Superadmin)
	revoked, err := s.Revoke(ctx, a.ID)
	if err != nil || revoked.RevokedAt == nil {
		t.Fatalf("Revoke = %+v, %v; want a revoked token", revoked, err)
	}
	res, err := s.GlobalSearch(ctx, usertoken.SearchInput{Filter: usertoken.Filter{
		RevokedAt: &query.TimeFilter{NotEquals: revoked.RevokedAt},
	}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != b.ID {
		t.Fatalf("by revokedAt notEquals = %+v, %v; want the token not revoked", res.Items, err)
	}
}
