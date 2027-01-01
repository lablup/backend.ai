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
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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

// env is a store over an ingress of a deployment and one of a session that has the same id as
// the deployment, each with one frontend. The user has a role on the ingresses of the project of
// the deployment only.
type env struct {
	pool   *pgxpool.Pool
	f      *sessionstoretest.Fixture
	store  *Store
	audit  *auditLog
	now    time.Time
	userID entity.UserID

	project             entity.ProjectID
	user, admin         context.Context
	monitor             context.Context
	frontend            ingressfrontendid.FrontendID
	ingress, ofOthers   ingress.IngressID
	deployment, session entity.RuntimeID
	group               uuid.UUID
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
	e.deployment = entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: target}
	e.session = entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: target}
	others := f.Project(domain)
	f.Provision(e.deployment, e.project.Runtime())
	f.Provision(e.session, others.Runtime())
	e.newTargets(domain.UUID(), target)
	e.group = uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingress_gateway_groups (id, name, purpose, network) VALUES (@id, 'web', 'authenticated', 'external')`, pgx.NamedArgs{"id": e.group})
	e.frontend = e.newFrontend(frontendRow{group: e.group, target: e.deployment, subdomain: "a"})
	e.ingress = e.ingressOf(e.frontend)
	e.ofOthers = e.ingressOf(e.newFrontend(frontendRow{group: e.group, target: e.session, subdomain: "b"}))
	f.Provision(e.ingress.Runtime(), e.project.Runtime())
	f.Provision(e.ofOthers.Runtime(), others.Runtime())
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: e.audit, Positions: writepos.New()},
		Now:      func() time.Time { return e.now },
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

// newTargets inserts the rows of the deployment and the session of the id, leaving out the rows
// they refer to.
func (e *env) newTargets(domain, id uuid.UUID) {
	e.f.T.Helper()
	ctx := e.f.T.Context()
	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`SET LOCAL session_replication_role = replica`,
			`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count)
				VALUES (@id, 'd', @user, @project, @domain, gen_random_uuid(), 'ready', 'ready', now(), now(), 1)`,
			`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES (@id, 's', 'interactive', 0, 1, gen_random_uuid(), @project, @user, 'running', 'strict', '{}', 'running', now(), now())`,
		} {
			if _, err := tx.Exec(ctx, sql, pgx.NamedArgs{"id": id, "domain": domain, "project": e.project.UUID(), "user": e.userID.UUID()}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.f.T.Fatal(err)
	}
}

// grant gives each permission in its own role: a row of permissions holds one bit.
func (e *env) grant(perms ...rbac.Permission) {
	for _, p := range perms {
		e.f.Grant(e.userID, e.project.Runtime(), ingress.Kind{}.Type(), p)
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

// A token is of the ingress: it stays when its frontends go.
func TestATokenIsOfTheIngress(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead, rbac.PermissionUpdate)
	issued, err := e.issue(e.user, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`DELETE FROM ingress_frontends WHERE id = @id`, pgx.NamedArgs{"id": e.frontend.UUID()})
	res, err := e.store.SearchTokens(e.user, e.ingress, ingressfrontend.TokenSearchInput{})
	if err != nil || !slices.Equal(ids(res), []ingressfrontendid.AccessTokenID{issued.AccessToken.ID}) {
		t.Fatalf("search = %v, %v", ids(res), err)
	}
	if _, err := e.issue(e.user, nil); err != nil {
		t.Errorf("issue on an ingress with no address: %v", err)
	}
}

type tokenRow struct {
	expiresAt *time.Time
	userID    *uuid.UUID
	// referred makes a dependency of a new deployment group refer to the token.
	referred bool
}

// insert adds a token row, as the paths other than IssueToken make them.
func (e *env) insert(r tokenRow) ingressfrontendid.AccessTokenID {
	id := entity.NewFieldID[ingressfrontendid.AccessTokenKind](uuid.Must(uuid.NewV7()))
	hash := sha256.Sum256([]byte(id.String()))
	args := pgx.NamedArgs{"id": id.UUID(), "ingress": e.ingress.UUID(), "hash": hash[:], "expires": r.expiresAt, "user": r.userID}
	const token = `INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at, user_id)
		VALUES (@id, @ingress, @hash, @expires, @user)`
	if !r.referred {
		e.exec(token, args)
		return id
	}
	args["group"], args["project"], args["owner"] = uuid.Must(uuid.NewV7()), e.project.UUID(), e.userID.UUID()
	e.exec(`WITH g AS (
			INSERT INTO deployment_groups (id, project_id, owner_id, name, state)
			VALUES (@group, @project, @owner, @group::uuid::text, 'ready') RETURNING id
		), c AS (
			INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
			SELECT g.id, n.name, 'deployment', gen_random_uuid(), '{}', 'waiting' FROM g, (VALUES ('a'), ('b')) n (name)
			RETURNING id, name
		), d AS (
			INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
			SELECT a.id, b.id, @id FROM c a, c b WHERE a.name = 'a' AND b.name = 'b'
		)
		`+token, args)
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
	return e.store.IssueToken(ctx, ingressfrontend.IssueTokenInput{IngressID: e.ingress, ExpiresAt: expires})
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
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(e.now.AddDate(0, 0, 90)) || got.UserID != nil || got.IngressID != e.ingress {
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

// setMaxDays changes the global value of the longest lifetime.
func (e *env) setMaxDays(days int) {
	e.f.T.Helper()
	e.exec(`UPDATE global_settings SET max_access_token_lifetime_days = @days`, pgx.NamedArgs{"days": days})
}

// The longest lifetime is the one each issue reads: one store follows every change.
func TestIssueTokenFollowsTheStoredMaximum(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionUpdate)
	for _, days := range []int{1, 3650, 30} {
		e.setMaxDays(days)
		at := e.now.AddDate(0, 0, days)
		issued, err := e.issue(e.user, &at)
		if err != nil || !issued.AccessToken.ExpiresAt.Equal(at) {
			t.Errorf("maximum of %d days: %v", days, err)
		}
		before := e.count(t)
		over := at.Add(time.Second)
		if _, err := e.issue(e.user, &over); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("over %d days: %v, want invalid input", days, err)
		}
		if n := e.count(t); n != before {
			t.Errorf("over %d days: %d tokens, want %d", days, n, before)
		}
	}
}

func TestIssueTokenWithoutExpiryTakesTheShorterLifetime(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionUpdate)
	for _, c := range []struct{ maxDays, want int }{{1, 1}, {30, 30}, {3650, 90}} {
		e.setMaxDays(c.maxDays)
		issued, err := e.issue(e.user, nil)
		if err != nil || !issued.AccessToken.ExpiresAt.Equal(e.now.AddDate(0, 0, c.want)) {
			t.Errorf("maximum of %d days: %+v, %v, want %d days", c.maxDays, issued.AccessToken, err, c.want)
		}
	}
}

func TestLoweringTheMaximumKeepsTheExpiryOfIssuedTokens(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead, rbac.PermissionUpdate)
	at := e.now.AddDate(0, 0, 365)
	issued, err := e.issue(e.user, &at)
	if err != nil {
		t.Fatal(err)
	}
	e.setMaxDays(1)
	if _, err := e.issue(e.user, nil); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.GetToken(e.user, issued.AccessToken.ID)
	if err != nil || !got.ExpiresAt.Equal(at) {
		t.Errorf("get = %+v, %v, want the expiry %v", got, err, at)
	}
}

// The personal token of one day, the shortest maximum, is taken.
func TestIssueMyTokenOfOneDayUnderTheShortestMaximum(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionUpdate)
	e.setMaxDays(1)
	at := e.now.Add(24 * time.Hour)
	issued, err := e.store.IssueMyToken(e.user, ingressfrontend.IssueTokenInput{IngressID: e.ingress, ExpiresAt: &at})
	if err != nil || !issued.AccessToken.ExpiresAt.Equal(at) {
		t.Errorf("issue = %+v, %v", issued.AccessToken, err)
	}
}

// endings are the requests after which an ingress takes no token: each changes one row.
func (e *env) endings() map[string]string {
	return map[string]string{
		"ingress deletion":       `UPDATE ingresses SET desired_state = 'purged' WHERE id = '` + e.ingress.String() + `'`,
		"deployment termination": `UPDATE deployments SET desired_state = 'terminated' WHERE id = '` + e.deployment.UUID.String() + `'`,
		"session termination":    `UPDATE sessions SET desired_state = 'terminated' WHERE id = '` + e.session.UUID.String() + `'`,
		"cancelled session":      `UPDATE sessions SET state = 'cancelled', terminated_at = now() WHERE id = '` + e.session.UUID.String() + `'`,
	}
}

// ingressOfEnding is the ingress whose issue the ending name refuses.
func (e *env) ingressOfEnding(name string) ingress.IngressID {
	if strings.Contains(name, "session") {
		return e.ofOthers
	}
	return e.ingress
}

func TestIssueTokenOfAnEndingIngress(t *testing.T) {
	for name := range (&env{}).endings() {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.exec(e.endings()[name], pgx.NamedArgs{})
			_, err := e.store.IssueToken(e.admin, ingressfrontend.IssueTokenInput{IngressID: e.ingressOfEnding(name)})
			if !errors.Is(err, errcode.Conflict) {
				t.Fatalf("issue = %v, want conflict", err)
			}
			if n := e.count(t); n != 0 {
				t.Errorf("%d tokens", n)
			}
		})
	}
}

func TestIssueTokenWaitsForAnEnding(t *testing.T) {
	for name := range (&env{}).endings() {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			ending, err := e.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ending.Rollback(context.WithoutCancel(ctx)) }()
			if _, err := ending.Exec(ctx, e.endings()[name]); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := e.store.IssueToken(e.admin, ingressfrontend.IssueTokenInput{IngressID: e.ingressOfEnding(name)})
				done <- err
			}()
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for waiting := false; !waiting; {
				select {
				case err := <-done:
					t.Fatalf("issue did not wait: %v", err)
				case <-tick.C:
					if err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := ending.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, errcode.Conflict) {
				t.Fatalf("issue = %v, want conflict", err)
			}
		})
	}
}

func TestPermissionsOfTheIngress(t *testing.T) {
	e := newEnv(t)
	token := e.insert(tokenRow{expiresAt: new(e.now.Add(time.Hour))})
	missingIngress := entity.NewID[ingress.Kind](uuid.Must(uuid.NewV7()))
	missingToken := entity.NewFieldID[ingressfrontendid.AccessTokenKind](uuid.Must(uuid.NewV7()))
	// Every permission on the target is no help.
	for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionHardDelete} {
		e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), p)
	}

	// answers is the error of each operation on the ingress and the token.
	answers := func(ctx context.Context, of ingress.IngressID, id ingressfrontendid.AccessTokenID) map[string]string {
		_, search := e.store.SearchTokens(ctx, of, ingressfrontend.TokenSearchInput{})
		_, get := e.store.GetToken(ctx, id)
		_, issue := e.store.IssueToken(ctx, ingressfrontend.IssueTokenInput{IngressID: of})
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
	unreadable := answers(e.user, e.ingress, token)
	missing := answers(e.user, missingIngress, missingToken)
	for name, got := range unreadable {
		if got != missing[name] {
			t.Errorf("%s of an unreadable ingress = %q, of a missing one %q", name, got, missing[name])
		}
	}
	if _, err := e.store.SearchTokens(e.admin, missingIngress, ingressfrontend.TokenSearchInput{}); !errors.Is(err, errcode.NotFound) {
		t.Errorf("search of a missing ingress as superadmin = %v, want not found", err)
	}

	e.grant(rbac.PermissionRead)
	if _, err := e.store.GetToken(e.user, token); err != nil {
		t.Errorf("get with READ: %v", err)
	}
	if res, err := e.store.SearchTokens(e.user, e.ingress, ingressfrontend.TokenSearchInput{}); err != nil || res.Total != 1 {
		t.Errorf("search with READ = %d, %v", res.Total, err)
	}
	if _, err := e.store.SearchTokens(e.user, e.ofOthers, ingressfrontend.TokenSearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("search of the ingress of another project = %v", err)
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
	if _, err := e.store.GetToken(e.monitor, token); err != nil {
		t.Errorf("get as monitor: %v", err)
	}
	if _, err := e.store.SearchTokens(e.monitor, e.ofOthers, ingressfrontend.TokenSearchInput{}); err != nil {
		t.Errorf("search as monitor: %v", err)
	}
	if _, err := e.store.PurgeToken(e.user, token); err != nil {
		t.Errorf("purge with UPDATE: %v", err)
	}
}

func TestPurgeToken(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead, rbac.PermissionUpdate)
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

	referred := e.insert(tokenRow{referred: true})
	if _, err := e.store.PurgeToken(e.user, referred); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of a token a dependency refers to = %v, want conflict", err)
	}
	got, err := e.store.GetToken(e.user, referred)
	if err != nil || got.ExpiresAt != nil {
		t.Errorf("token a dependency refers to = %+v, %v", got, err)
	}
	expiring := e.insert(tokenRow{referred: true, expiresAt: new(e.now.Add(time.Hour))})
	if _, err := e.store.PurgeToken(e.admin, expiring); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of an expiring token a dependency refers to = %v, want conflict", err)
	}
}

func TestSearchTokens(t *testing.T) {
	e := newEnv(t)
	user := e.userID.UUID()
	expired := e.insert(tokenRow{expiresAt: new(e.now.Add(-time.Hour))})
	personal := e.insert(tokenRow{expiresAt: new(e.now.Add(time.Hour)), userID: &user})
	referred := e.insert(tokenRow{referred: true})

	in := ingressfrontend.TokenSearchInput{Order: []query.Order[ingressfrontend.TokenOrderField]{{Field: ingressfrontend.TokenOrderExpiresAt, Direction: query.Asc}}}
	res, err := e.store.SearchTokens(e.admin, e.ingress, in)
	if err != nil || !slices.Equal(ids(res), []ingressfrontendid.AccessTokenID{expired, personal, referred}) {
		t.Fatalf("search = %v, %v", ids(res), err)
	}
	if res.Items[0].UserID != nil || res.Items[1].UserID == nil || *res.Items[1].UserID != e.userID {
		t.Errorf("users = %v, %v", res.Items[0].UserID, res.Items[1].UserID)
	}
	in.Filter.ExpiresAt = &query.TimeFilter{Before: &e.now}
	res, err = e.store.SearchTokens(e.admin, e.ingress, in)
	if err != nil || !slices.Equal(ids(res), []ingressfrontendid.AccessTokenID{expired}) {
		t.Errorf("expired = %v, %v", ids(res), err)
	}
	res, err = e.store.SearchTokens(e.admin, e.ofOthers, ingressfrontend.TokenSearchInput{})
	if err != nil || res.Total != 0 {
		t.Errorf("another ingress = %v, %v", ids(res), err)
	}
}

func TestTokenOrderIndexes(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	s := newUnconnected(t)
	searchtest.CheckOrderIndexes(t, pool, s.spec, s.orders)
}

func TestIssueMyToken(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionRead, rbac.PermissionUpdate)
	in := ingressfrontend.IssueTokenInput{IngressID: e.ingress}

	// A request that runs as another user is refused, whoever the requester and the acting
	// user are, and so is a context with no acting user.
	acting := requestctx.ActorUser{ID: e.userID, Role: rbac.Superadmin}
	other := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	for name, c := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"as another user": {requestctx.WithActor(e.user, requestctx.UserActor(other, acting)), errcode.Forbidden},
		"worker":          {requestctx.WithActor(e.user, requestctx.WorkerActor()), errcode.Unauthorized},
		"no actor":        {t.Context(), errcode.Unauthorized},
	} {
		if _, err := e.store.IssueMyToken(c.ctx, in); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	if n := e.count(t); n != 0 {
		t.Fatalf("%d tokens after the refused issues", n)
	}
	if got := strings.Join(e.audit.entries, "\n"); !strings.Contains(got, "create_my_ingress_access_token") || !strings.Contains(got, fmt.Sprintf("Result:%d", audit.Refused)) {
		t.Error("no audit record of the refusal")
	}

	res, err := e.store.IssueMyToken(e.user, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.AccessToken.UserID; got == nil || *got != e.userID {
		t.Errorf("user of the token: %v, want %v", got, e.userID)
	}
}

// The clock of e.now is months behind that of the database, so the expiry is compared with the
// given time only.
func TestExchangeAppCodeTakesOneCodeOnce(t *testing.T) {
	e := newEnv(t)
	e.grant(rbac.PermissionUpdate)
	var session uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, sha256('s'), now()) RETURNING id`,
		e.userID.UUID()).Scan(&session); err != nil {
		t.Fatal(err)
	}
	hash := func(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
	code, state, cookie := hash(1), hash(2), hash(3)
	expires := e.now.Add(time.Minute)
	e.exec(`INSERT INTO ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, code_hash, code_expires_at, state_hash, return_path)
		VALUES (@frontend, @ingress, @session, @code, @expires, @state, '/next')`, pgx.NamedArgs{
		"frontend": e.frontend.UUID(), "ingress": e.ingress.UUID(), "session": session, "code": code, "expires": expires, "state": state,
	})
	valid := ingressfrontend.CodeExchange{
		Frontend: ingressfrontend.AppFrontend{ID: e.frontend, IngressID: e.ingress}, SessionID: entity.NewFieldID[entity.LoginSessionKind](session),
		CodeHash: code, StateHash: state, CookieHash: cookie, Now: expires.Add(-time.Second),
	}
	for name, change := range map[string]func(*ingressfrontend.CodeExchange){
		"at the expiry": func(in *ingressfrontend.CodeExchange) { in.Now = expires },
		"another state": func(in *ingressfrontend.CodeExchange) { in.StateHash = hash(4) },
		"another code":  func(in *ingressfrontend.CodeExchange) { in.CodeHash = hash(4) },
		"another frontend": func(in *ingressfrontend.CodeExchange) {
			in.Frontend.ID = entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
		},
		"another session": func(in *ingressfrontend.CodeExchange) {
			in.SessionID = entity.NewFieldID[entity.LoginSessionKind](uuid.Must(uuid.NewV7()))
		},
	} {
		in := valid
		change(&in)
		if _, err := e.store.ExchangeAppCode(e.user, in); !errors.Is(err, errcode.NotFound) {
			t.Errorf("%s = %v, want not found", name, err)
		}
	}
	got, err := e.store.ExchangeAppCode(e.user, valid)
	if err != nil || got != "/next" {
		t.Fatalf("exchange = %q, %v", got, err)
	}
	var left int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_access_logins WHERE code_hash IS NULL AND code_expires_at IS NULL AND cookie_hash = $1`,
		cookie).Scan(&left); err != nil || left != 1 {
		t.Errorf("rows with the cookie and no code = %d, %v", left, err)
	}
	if _, err := e.store.ExchangeAppCode(e.user, valid); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a used code = %v, want not found", err)
	}
}
