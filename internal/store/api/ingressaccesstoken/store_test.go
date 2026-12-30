package ingressaccesstokenstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// auditLog keeps the text of every entry.
type auditLog struct {
	mu      sync.Mutex
	entries []string
}

func (a *auditLog) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, fmt.Sprintf("%+v", e))
	return nil
}

// env is a store over a frontend of a deployment and one of a session that has the same id as
// the deployment. The user has a role on the deployments of the project only.
type env struct {
	pool   *pgxpool.Pool
	f      *sessionstoretest.Fixture
	store  *Store
	audit  *auditLog
	now    time.Time
	userID entity.UserID

	project            entity.ProjectID
	user, admin        context.Context
	monitor            context.Context
	frontend, ofOthers ingressfrontendid.FrontendID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	e := &env{pool: pool, f: f, audit: &auditLog{}, now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	domain := f.Domain()
	e.userID = f.User(domain)
	e.project = f.Project(domain)
	target := uuid.Must(uuid.NewV7())
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: target}
	session := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: target}
	f.Provision(deployment, e.project.Runtime())
	f.Provision(session, f.Project(domain).Runtime())
	group := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingress_gateway_groups (id, name, purpose, network) VALUES (@id, 'web', 'authenticated', 'external')`, pgx.NamedArgs{"id": group})
	e.frontend = e.newFrontend(frontendRow{group: group, target: deployment, subdomain: "a"})
	e.ofOthers = e.newFrontend(frontendRow{group: group, target: session, subdomain: "b"})
	s, err := New(Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: e.audit, Positions: writepos.New(),
		Now: func() time.Time { return e.now },
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	e.store = s
	e.user = sessionstoretest.Actor(e.userID, rbac.User)
	e.admin = sessionstoretest.Actor(e.userID, rbac.Superadmin)
	e.monitor = sessionstoretest.Actor(e.userID, rbac.Monitor)
	return e
}

// grant gives each permission in its own role: a row of permissions holds one bit.
func (e *env) grant(perms ...rbac.Permission) {
	for _, p := range perms {
		e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), p)
	}
}

func (e *env) exec(sql string, args pgx.NamedArgs) {
	e.f.T.Helper()
	if _, err := e.pool.Exec(e.f.T.Context(), sql, args); err != nil {
		e.f.T.Fatalf("%s: %v", sql, err)
	}
}

type frontendRow struct {
	group     uuid.UUID
	target    entity.RuntimeID
	subdomain string
}

// newFrontend inserts a backend of the target and its frontend with the rows of its name and port.
func (e *env) newFrontend(r frontendRow) ingressfrontendid.FrontendID {
	id := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	var app *string
	if r.target.Type == (entity.SessionKind{}).Type() {
		app = new("jupyter")
	}
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES (@type, @entity) RETURNING id, entity_type, entity_id),
		b AS (
			INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) SELECT entity_type, entity_id, @app::text, id FROM i RETURNING ingress_id),
		f AS (
			INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
			SELECT @id, ingress_id, @group, @subdomain, 443 FROM b RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT @group, @subdomain, id FROM f)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT @group, 443, id FROM f`,
		pgx.NamedArgs{"id": id.UUID(), "type": string(r.target.Type), "entity": r.target.UUID, "app": app, "group": r.group, "subdomain": r.subdomain})
	return id
}

func (e *env) ingressOf(frontend ingressfrontendid.FrontendID) ingress.IngressID {
	e.f.T.Helper()
	var id ingress.IngressID
	if err := e.pool.QueryRow(e.f.T.Context(), `SELECT ingress_id FROM ingress_frontends WHERE id = $1`, frontend.UUID()).Scan(&id); err != nil {
		e.f.T.Fatal(err)
	}
	return id
}

// address adds another address of the ingress of the frontend of, in the same group.
func (e *env) address(of ingressfrontendid.FrontendID, subdomain string) ingressfrontendid.FrontendID {
	id := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	group := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingress_gateway_groups (id, name, purpose, network) VALUES (@id, @name, 'authenticated', 'external')`,
		pgx.NamedArgs{"id": group, "name": subdomain})
	e.exec(`WITH f AS (
			INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
			SELECT @id, ingress_id, @group, @subdomain, 443 FROM ingress_frontends WHERE id = @of RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT @group, @subdomain, id FROM f)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT @group, 443, id FROM f`,
		pgx.NamedArgs{"id": id.UUID(), "of": of.UUID(), "group": group, "subdomain": subdomain})
	return id
}

// A token is of the ingress: each of its addresses finds it, and it stays when a frontend goes.
func TestATokenIsOfTheIngress(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead)
	second := e.address(e.frontend, "c")
	token := e.insert(tokenRow{expiresAt: new(e.now.Add(time.Hour))})
	search := func(f ingressfrontendid.FrontendID) []ingressfrontendid.AccessTokenID {
		res, err := e.store.SearchTokens(e.user, f, ingressfrontend.TokenSearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		return ids(res)
	}
	if got := search(second); !slices.Equal(got, []ingressfrontendid.AccessTokenID{token}) {
		t.Fatalf("search of the second address = %v", got)
	}
	e.exec(`DELETE FROM ingress_frontends WHERE id = @id`, pgx.NamedArgs{"id": e.frontend.UUID()})
	if got := search(second); !slices.Equal(got, []ingressfrontendid.AccessTokenID{token}) {
		t.Fatalf("search after the first frontend went = %v", got)
	}
}

type tokenRow struct {
	expiresAt         *time.Time
	userID, groupOfID *uuid.UUID
}

// insert adds a token row, as the paths other than IssueToken make them.
func (e *env) insert(r tokenRow) ingressfrontendid.AccessTokenID {
	id := entity.NewFieldID[ingressfrontendid.AccessTokenKind](uuid.Must(uuid.NewV7()))
	hash := sha256.Sum256([]byte(id.String()))
	e.exec(`INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at, user_id, deployment_group_id)
		VALUES (@id, (SELECT ingress_id FROM ingress_frontends WHERE id = @frontend), @hash, @expires, @user, @group)`,
		pgx.NamedArgs{"id": id.UUID(), "frontend": e.frontend.UUID(), "hash": hash[:], "expires": r.expiresAt, "user": r.userID, "group": r.groupOfID})
	return id
}

func (e *env) deploymentGroup() uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO deployment_groups (id, project_id, owner_id, name, state) VALUES (@id, @project, @user, 'g', 'ready')`,
		pgx.NamedArgs{"id": id, "project": e.project.UUID(), "user": e.userID.UUID()})
	return id
}

func (e *env) count(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_access_tokens`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) issue(ctx context.Context, expires *time.Time) (ingressfrontend.IssuedToken, error) {
	return e.store.IssueToken(ctx, ingressfrontend.IssueTokenInput{FrontendID: e.frontend, ExpiresAt: expires})
}

func ids(res query.Result[ingressfrontend.AccessToken]) []ingressfrontendid.AccessTokenID {
	out := make([]ingressfrontendid.AccessTokenID, len(res.Items))
	for i, item := range res.Items {
		out[i] = item.ID
	}
	return out
}

func TestIssueToken(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead, rbac.PermissionUpdate)
	issued, err := e.issue(e.user, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := issued.AccessToken
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(e.now.AddDate(0, 0, 90)) || got.UserID != nil || got.DeploymentGroupID != nil || got.IngressID != e.ingressOf(e.frontend) {
		t.Errorf("issued = %+v", got)
	}
	row, secret, _ := strings.Cut(string(issued.Token), ".")
	if row != got.ID.String() {
		t.Error("the token does not start with its row id")
	}
	var stored []byte
	var text string
	if err := e.pool.QueryRow(t.Context(), `SELECT token_hash, t::text FROM ingress_access_tokens t`).Scan(&stored, &text); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256([]byte(secret)); !bytes.Equal(sum[:], stored) {
		t.Error("the stored hash is not the SHA-256 of the secret")
	}
	read, err := e.store.GetToken(e.user, got.ID)
	if err != nil || read.ID != got.ID || !read.ExpiresAt.Equal(*got.ExpiresAt) {
		t.Errorf("get = %+v, %v", read, err)
	}
	if len(e.audit.entries) != 1 {
		t.Fatalf("%d audit entries, want the one of the issue", len(e.audit.entries))
	}
	for name, out := range map[string]string{"row": text, "audit": e.audit.entries[0]} {
		if strings.Contains(out, secret) {
			t.Errorf("the %s has the secret", name)
		}
	}
}

func TestIssueTokenExpiry(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionUpdate)
	for name, at := range map[string]time.Time{"past": e.now.Add(-time.Hour), "now": e.now, "over 365 days": e.now.AddDate(0, 0, 366)} {
		if _, err := e.issue(e.user, &at); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
	if n := e.count(t); n != 0 {
		t.Errorf("%d tokens after the refusals", n)
	}
	at := e.now.AddDate(0, 0, 365)
	issued, err := e.issue(e.user, &at)
	if err != nil || !issued.AccessToken.ExpiresAt.Equal(at) {
		t.Errorf("365 days: %v", err)
	}
}

func TestIssueTokenOfAReleasingFrontend(t *testing.T) {
	e := newEnv(t)
	e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = @id`, pgx.NamedArgs{"id": e.frontend.UUID()})
	if _, err := e.issue(e.admin, nil); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("issue = %v, want conflict", err)
	}
	if n := e.count(t); n != 0 {
		t.Errorf("%d tokens", n)
	}
}

func TestIssueTokenWaitsForARelease(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	release, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = release.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := release.Exec(ctx, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontend.UUID()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.issue(e.admin, nil)
		done <- err
	}()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for waiting := false; !waiting; {
		select {
		case err := <-done:
			t.Fatalf("issue did not wait for the release: %v", err)
		case <-tick.C:
			if err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := release.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errcode.Conflict) {
		t.Fatalf("issue = %v, want conflict", err)
	}
}

func TestPermissionsOfTheTarget(t *testing.T) {
	e := newEnv(t)
	token := e.insert(tokenRow{expiresAt: new(e.now.Add(time.Hour))})
	missingFrontend := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	missingToken := entity.NewFieldID[ingressfrontendid.AccessTokenKind](uuid.Must(uuid.NewV7()))

	// answers is the error of each operation on the frontend and the token.
	answers := func(ctx context.Context, f ingressfrontendid.FrontendID, id ingressfrontendid.AccessTokenID) map[string]string {
		_, search := e.store.SearchTokens(ctx, f, ingressfrontend.TokenSearchInput{})
		_, get := e.store.GetToken(ctx, id)
		_, issue := e.store.IssueToken(ctx, ingressfrontend.IssueTokenInput{FrontendID: f})
		_, purge := e.store.PurgeToken(ctx, id)
		out := map[string]string{}
		for name, err := range map[string]error{"search": search, "get": get, "issue": issue, "purge": purge} {
			if !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("%s = %v, want invalid input", name, err)
				continue
			}
			out[name] = err.Error()
		}
		return out
	}
	unreadable := answers(e.user, e.frontend, token)
	missing := answers(e.user, missingFrontend, missingToken)
	for name, got := range unreadable {
		if got != missing[name] {
			t.Errorf("%s of an unreadable frontend = %q, of a missing one %q", name, got, missing[name])
		}
	}

	e.grant(rbac.PermissionRead)
	if _, err := e.store.GetToken(e.user, token); err != nil {
		t.Errorf("get with READ: %v", err)
	}
	if res, err := e.store.SearchTokens(e.user, e.frontend, ingressfrontend.TokenSearchInput{}); err != nil || res.Total != 1 {
		t.Errorf("search with READ = %d, %v", res.Total, err)
	}
	// The session has the id of the deployment: the rights on the deployment do not reach it.
	if _, err := e.store.SearchTokens(e.user, e.ofOthers, ingressfrontend.TokenSearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("search of the session of the same id = %v", err)
	}
	for name, ctx := range map[string]context.Context{"READ": e.user, "monitor": e.monitor} {
		if _, err := e.issue(ctx, nil); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("issue with %s = %v, want forbidden", name, err)
		}
		if _, err := e.store.PurgeToken(ctx, token); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("purge with %s = %v, want forbidden", name, err)
		}
	}
	e.grant(rbac.PermissionUpdate)
	if _, err := e.issue(e.user, nil); err != nil {
		t.Errorf("issue with UPDATE: %v", err)
	}
	if _, err := e.store.PurgeToken(e.user, token); err == nil {
		t.Error("UPDATE purged a token")
	}
	if _, err := e.store.GetToken(e.monitor, token); err != nil {
		t.Errorf("get as monitor: %v", err)
	}
	if _, err := e.store.SearchTokens(e.monitor, e.ofOthers, ingressfrontend.TokenSearchInput{}); err != nil {
		t.Errorf("search as monitor: %v", err)
	}
	e.grant(rbac.PermissionHardDelete)
	if _, err := e.store.PurgeToken(e.user, token); err != nil {
		t.Errorf("purge with HARD_DELETE: %v", err)
	}
}

func TestPurgeToken(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead, rbac.PermissionHardDelete)
	token := e.insert(tokenRow{expiresAt: new(e.now.Add(time.Hour))})
	purged, err := e.store.PurgeToken(e.user, token)
	if err != nil || purged.ID != token {
		t.Fatalf("purge = %+v, %v", purged, err)
	}
	if _, err := e.store.PurgeToken(e.user, token); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("second purge = %v", err)
	}
	if _, err := e.store.PurgeToken(e.admin, token); !errors.Is(err, errcode.NotFound) {
		t.Errorf("second purge as superadmin = %v, want not found", err)
	}
	if _, err := e.store.GetToken(e.admin, token); !errors.Is(err, errcode.NotFound) {
		t.Errorf("get after the purge = %v, want not found", err)
	}

	group := e.deploymentGroup()
	ofGroup := e.insert(tokenRow{groupOfID: &group})
	if _, err := e.store.PurgeToken(e.user, ofGroup); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of a group token = %v, want conflict", err)
	}
	got, err := e.store.GetToken(e.user, ofGroup)
	if err != nil || got.ExpiresAt != nil || got.DeploymentGroupID == nil || got.DeploymentGroupID.UUID() != group {
		t.Errorf("group token = %+v, %v", got, err)
	}
}

func TestSearchTokens(t *testing.T) {
	e := newEnv(t)
	user := e.userID.UUID()
	group := e.deploymentGroup()
	expired := e.insert(tokenRow{expiresAt: new(e.now.Add(-time.Hour))})
	personal := e.insert(tokenRow{expiresAt: new(e.now.Add(time.Hour)), userID: &user})
	ofGroup := e.insert(tokenRow{groupOfID: &group})

	in := ingressfrontend.TokenSearchInput{Order: []query.Order[ingressfrontend.TokenOrderField]{{Field: ingressfrontend.TokenOrderExpiresAt, Direction: query.Asc}}}
	res, err := e.store.SearchTokens(e.admin, e.frontend, in)
	if err != nil || !slices.Equal(ids(res), []ingressfrontendid.AccessTokenID{expired, personal, ofGroup}) {
		t.Fatalf("search = %v, %v", ids(res), err)
	}
	if res.Items[0].UserID != nil || res.Items[1].UserID == nil || *res.Items[1].UserID != e.userID {
		t.Errorf("users = %v, %v", res.Items[0].UserID, res.Items[1].UserID)
	}
	in.Filter.ExpiresAt = &query.TimeFilter{Before: &e.now}
	res, err = e.store.SearchTokens(e.admin, e.frontend, in)
	if err != nil || !slices.Equal(ids(res), []ingressfrontendid.AccessTokenID{expired}) {
		t.Errorf("expired = %v, %v", ids(res), err)
	}
	res, err = e.store.SearchTokens(e.admin, e.ofOthers, ingressfrontend.TokenSearchInput{})
	if err != nil || res.Total != 0 {
		t.Errorf("another frontend = %v, %v", ids(res), err)
	}
}

func TestTokenOrderIndexes(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	s := newUnconnected(t)
	searchtest.CheckOrderIndexes(t, pool, s.spec, s.orders)
}
