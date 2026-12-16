package scanstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	scanstore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// countWake counts the Machine wake-ups.
type countWake struct{ n int }

func (w *countWake) Notify(entity.Type) { w.n++ }

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	scans *scanstore.Store
	pool  *pgxpool.Pool
	wake  *countWake
	admin context.Context
	user  context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	pools := db.NewPools(pool, nil, nil, "")
	wake := &countWake{}
	scans, err := scanstore.New(scanstore.Deps{Pools: pools, Gate: gate, Audit: dropAudit{}, History: history.New(), Positions: writepos.New(), Wakeup: wake})
	if err != nil {
		t.Fatal(err)
	}
	return env{scans: scans, pool: pool, wake: wake, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// newNamespace inserts a ready server of the type and a namespace under it.
func (e env) newNamespace(t *testing.T, typ string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	var server uuid.UUID
	name := "cr" + suffix() + ".example.com"
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO container_registries (registry_name, url, type, settings, ssl_verify) VALUES ($1, $2, $3, '{}', true) RETURNING id`,
		name, "https://"+name, typ).Scan(&server)
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO container_registry_namespaces (registry_id, namespace, settings, is_global) VALUES ($1, 'library', '{}', true) RETURNING id`,
		server).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ContainerRegistryNamespaceKind](id)
}

func wantKind(t *testing.T, what string, err error, want errcode.Kind) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: no error, want %v", what, want)
	}
	if k, ok := errcode.KindOf(err); !ok || k != want {
		t.Fatalf("%s: kind = %v (%v), want %v", what, k, err, want)
	}
}

func ref(s string) *string { return &s }

func TestRequestMakesAPendingScanAndWakesTheMachine(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	v, err := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{})
	if err != nil {
		t.Fatal(err)
	}
	if v.State != registrynamespace.ScanPending || v.DesiredState != registrynamespace.ScanDesiredSucceeded || v.Reference != nil || v.NamespaceID != ns {
		t.Fatalf("scan = %+v", v)
	}
	if e.wake.n != 1 {
		t.Errorf("wake-ups = %d, want 1", e.wake.n)
	}
	got, err := e.scans.Get(e.admin, v.ID)
	if err != nil || got.ID != v.ID {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
}

func TestRepeatedRequestReturnsTheUnfinishedWholeScan(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	first, err := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{})
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"pending", "running"} {
		if _, err := e.pool.Exec(t.Context(), `UPDATE container_registry_namespace_scans SET state = $2 WHERE id = $1`, first.ID.UUID(), state); err != nil {
			t.Fatal(err)
		}
		again, err := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{})
		if err != nil || again.ID != first.ID {
			t.Fatalf("while %s: scan = %+v, %v, want %v", state, again, err, first.ID)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE container_registry_namespace_scans SET state = 'succeeded', desired_state = NULL WHERE id = $1`, first.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	next, err := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{})
	if err != nil || next.ID == first.ID {
		t.Fatalf("after the end: scan = %+v, %v", next, err)
	}
}

func TestRequestOfOneReferenceIsNotMerged(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	a, err := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{Reference: ref("python:3.12")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{Reference: ref("python:3.12")})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a.Reference == nil || *a.Reference != "python:3.12" {
		t.Fatalf("scans = %+v, %+v", a, b)
	}
}

func TestRequestErrors(t *testing.T) {
	e := newEnv(t)
	local := e.newNamespace(t, "local")
	harbor := e.newNamespace(t, "harbor2")
	missing := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	_, err := e.scans.Request(e.admin, local, registrynamespace.ScanInput{})
	wantKind(t, "a local registry", err, errcode.Conflict)
	_, err = e.scans.Request(e.admin, missing, registrynamespace.ScanInput{})
	if err == nil {
		t.Error("a missing namespace was scanned")
	}
	if _, err = e.scans.Request(e.user, harbor, registrynamespace.ScanInput{}); err == nil {
		t.Error("a user with no UPDATE scanned the namespace")
	}
	_, err = e.scans.Request(e.admin, harbor, registrynamespace.ScanInput{Reference: ref("")})
	wantKind(t, "an empty reference", err, errcode.InvalidInput)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_extensions (kind, name, enabled) VALUES ('container_registry', 'harbor2', false)
		ON CONFLICT (kind, name) DO UPDATE SET enabled = false`); err != nil {
		t.Fatal(err)
	}
	_, err = e.scans.Request(e.admin, harbor, registrynamespace.ScanInput{})
	wantKind(t, "a type turned off", err, errcode.Conflict)
}

func TestListByNamespaceReturnsTheLatestFirst(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	first, _ := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{Reference: ref("a:1")})
	second, _ := e.scans.Request(e.admin, ns, registrynamespace.ScanInput{Reference: ref("b:1")})
	res, err := e.scans.ListByNamespace(e.admin, registrynamespace.ScanListInput{Namespaces: []entity.ContainerRegistryNamespaceID{ns}, Page: query.Page{}})
	if err != nil || len(res.Successes) != 1 {
		t.Fatalf("ListByNamespace() = %+v, %v", res, err)
	}
	items := res.Successes[0].Page.Items
	if len(items) != 2 || items[0].ID != second.ID || items[1].ID != first.ID {
		t.Fatalf("items = %+v", items)
	}
}

// issue stores the hash of a secret for the namespace and returns the secret.
func (e env) issue(t *testing.T, ns entity.ContainerRegistryNamespaceID) string {
	t.Helper()
	const secret = "0123456789abcdef"
	if _, err := e.pool.Exec(t.Context(), `UPDATE container_registry_namespaces SET webhook_secret_hash = $2 WHERE id = $1`, ns.UUID(), registrynamespace.HashSecret(secret)); err != nil {
		t.Fatal(err)
	}
	return secret
}

func push(namespace string, tags ...string) registrynamespace.WebhookEvent {
	return registrynamespace.WebhookEvent{Type: "PUSH_ARTIFACT", Namespace: namespace, Repository: "python", Tags: tags}
}

func countScans(t *testing.T, e env, ns entity.ContainerRegistryNamespaceID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM container_registry_namespace_scans WHERE namespace_id = $1`, ns.UUID()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWebhookWithAWrongSecretIsRejectedAndMakesNoScan(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	secret := e.issue(t, ns)
	for name, header := range map[string]string{"wrong": "nope", "empty": "", "a longer secret": secret + "x"} {
		err := e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: ns, Secret: header, Event: push("library", "3.12")})
		wantKind(t, name, err, errcode.Unauthorized)
	}
	if n := countScans(t, e, ns); n != 0 {
		t.Fatalf("scans = %d, want 0", n)
	}
}

func TestWebhookOfANamespaceWithNoSecretOrNoRowOrNoWebhookTypeIsUnauthorized(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	err := e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: ns, Secret: "x", Event: push("library", "1")})
	wantKind(t, "no hash", err, errcode.Unauthorized)
	missing := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	err = e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: missing, Secret: "x", Event: push("library", "1")})
	wantKind(t, "no row", err, errcode.Unauthorized)
	docker := e.newNamespace(t, "docker")
	secret := e.issue(t, docker)
	err = e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: docker, Secret: secret, Event: push("library", "1")})
	wantKind(t, "a type with no webhook", err, errcode.Unauthorized)
}

func TestWebhookOtherEventsAreIgnoredAndAForeignNamespaceIsInvalid(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "harbor2")
	secret := e.issue(t, ns)
	other := registrynamespace.WebhookEvent{Type: "DELETE_ARTIFACT", Namespace: "library", Repository: "python", Tags: []string{"1"}}
	if err := e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: ns, Secret: secret, Event: other}); err != nil {
		t.Fatal(err)
	}
	err := e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: ns, Secret: secret, Event: push("other", "1")})
	wantKind(t, "a foreign namespace", err, errcode.InvalidInput)
	err = e.scans.Receive(context.Background(), registrynamespace.WebhookInput{NamespaceID: ns, Secret: secret, Event: push("library", "1")})
	wantKind(t, "a verified push", err, errcode.NotImplemented)
	if n := countScans(t, e, ns); n != 0 {
		t.Fatalf("scans = %d, want 0", n)
	}
}
