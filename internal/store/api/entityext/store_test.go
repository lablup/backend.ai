package entityextstore_test

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

const kind entityext.Kind = "container_registry"

type spec struct{}

// recorder writes the audit entries into the table audit_probe in the transaction of the
// operation, so a test sees whether they commit with it.
type recorder struct{}

func (recorder) Record(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	msg := ""
	if e.Err != nil {
		msg = e.Err.Error()
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_probe (action_name, kind, result, error, description) VALUES ($1, $2, $3, $4, $5)`,
		e.Operation.ActionName, string(e.Kind), int(e.Result), msg, e.Description)
	return err
}

type auditRow struct {
	action string
	kind   string
	result audit.Result
	err    string
	desc   string
}

func newRegistry(t *testing.T) *entityext.Registry[spec] {
	t.Helper()
	shape, err := entityext.NewShape[struct {
		URL string `json:"url"`
	}](nil)
	if err != nil {
		t.Fatal(err)
	}
	r := entityext.NewRegistry[spec](kind)
	for _, e := range []entityext.Extension[spec]{
		{Name: "docker", Settings: shape},
		{Name: "harbor", Settings: shape},
		{Name: "local", Settings: shape, Disableable: entityext.CannotDisable},
	} {
		if err := r.Register(e); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// replica is one API server: its registry, store and notifier on a shared database.
type replica struct {
	reg      *entityext.Registry[spec]
	store    *entityextstore.Store
	notifier *wakeup.Notifier
	cfg      db.Config
}

type env struct {
	pool  *pgxpool.Pool
	url   string
	admin context.Context
	user  context.Context
	mon   context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), `CREATE TABLE audit_probe (
		id bigserial PRIMARY KEY, action_name text NOT NULL, kind text NOT NULL, result int NOT NULL, error text NOT NULL, description text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return &env{
		pool: pool, url: dbtest.URL(t, pool),
		admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), mon: userCtx(rbac.Monitor),
	}
}

// newReplica builds a server on the database of e. It loads no state.
func (e *env) newReplica(t *testing.T) *replica {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	notifier, err := entityextstore.NewNotifier(e.pool, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	reg := newRegistry(t)
	store, err := entityextstore.New(entityextstore.Deps{
		Pipeline:   pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder{}, Positions: writepos.New()},
		Registries: []entityext.Switchable{reg},
		Notifier:   notifier,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := db.Options{URL: e.url}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	return &replica{reg: reg, store: store, notifier: notifier, cfg: cfg}
}

// runNotifier runs the notifier of r until the test ends.
func (r *replica) runNotifier(t *testing.T) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- r.notifier.Run(t.Context()) }()
	t.Cleanup(func() {
		// The context of the test ends before the cleanup runs, so Run is returning.
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

// runListener runs the listener of r until the test ends. The reload tick is long, so a
// change in the test arrives through a notification.
func (r *replica) runListener(t *testing.T) {
	t.Helper()
	r.runListenerEvery(t, time.Hour)
}

// runListenerEvery runs the listener of r with a reload tick of every.
func (r *replica) runListenerEvery(t *testing.T, every time.Duration) {
	t.Helper()
	r.runListenerOptions(t, entityextstore.ListenerOptions{ReloadInterval: every})
}

// runListenerOptions runs the listener of r with o and a short retry interval.
func (r *replica) runListenerOptions(t *testing.T, o entityextstore.ListenerOptions) {
	t.Helper()
	o.RetryInterval = 10 * time.Millisecond
	l, err := entityextstore.NewListener(r.store, r.cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.Run(t.Context()) }()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

func (e *env) audits(t *testing.T) []auditRow {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT action_name, kind, result, error, description FROM audit_probe ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		var result int
		if err := rows.Scan(&r.action, &r.kind, &result, &r.err, &r.desc); err != nil {
			t.Fatal(err)
		}
		r.result = audit.Result(result)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) stateRows(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_extensions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantKind(t *testing.T, err error, k errcode.Kind) {
	t.Helper()
	if !errors.Is(err, k) {
		t.Fatalf("err = %v, want kind %s", err, k)
	}
}

func enabledNames(r *replica) []entityext.Name {
	var out []entityext.Name
	for _, d := range r.reg.List(false) {
		out = append(out, d.Name)
	}
	return out
}

func wantEnabled(t *testing.T, r *replica, want ...entityext.Name) {
	t.Helper()
	if got := enabledNames(r); !slices.Equal(got, want) {
		t.Fatalf("enabled = %v, want %v", got, want)
	}
}

// listen starts a connection that listens on the channel of the entity extension states.
func (e *env) listen(t *testing.T) *pgx.Conn {
	t.Helper()
	cfg, err := db.Options{URL: e.url}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.OpenListener(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })
	if _, err := conn.Exec(t.Context(), "LISTEN "+entityextstore.Channel); err != nil {
		t.Fatal(err)
	}
	return conn
}

// wait returns the payloads received within d.
func wait(conn *pgx.Conn, d time.Duration) []string {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var payloads []string
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return payloads
		}
		payloads = append(payloads, n.Payload)
	}
}

// eventually waits until cond holds.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// No state row means enabled: a load of an empty table leaves every entity extension enabled.
func TestNoStateRowMeansEnabled(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	if err := r.store.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantEnabled(t, r, "docker", "harbor", "local")
}

// Disable leaves the entity extension out of the list; enable brings it back. The change is
// in the registry of the server that made it, and the table holds the state.
func TestDisableThenEnable(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)

	st, err := r.store.Disable(e.admin, kind, "harbor")
	if err != nil || st != (entityext.State{Name: "harbor", Enabled: false}) {
		t.Fatalf("Disable = %+v, %v", st, err)
	}
	wantEnabled(t, r, "docker", "local")
	var enabled bool
	if err := e.pool.QueryRow(t.Context(), `SELECT enabled FROM entity_extensions WHERE kind = $1 AND name = 'harbor'`, string(kind)).Scan(&enabled); err != nil || enabled {
		t.Fatalf("row: enabled %v, %v", enabled, err)
	}

	st, err = r.store.Enable(e.admin, kind, "harbor")
	if err != nil || st != (entityext.State{Name: "harbor", Enabled: true}) {
		t.Fatalf("Enable = %+v, %v", st, err)
	}
	wantEnabled(t, r, "docker", "harbor", "local")

	// A superadmin list shows every entity extension with its state.
	if _, err := r.store.Disable(e.admin, kind, "docker"); err != nil {
		t.Fatal(err)
	}
	all := r.reg.List(true)
	if len(all) != 3 || all[0].Name != "docker" || all[0].Enabled || !all[1].Enabled {
		t.Fatalf("list all = %+v", all)
	}
	got := e.audits(t)
	if len(got) != 3 || got[0].action != "disable_entity_extension" || got[1].action != "enable_entity_extension" {
		t.Fatalf("audit rows = %+v", got)
	}
	for _, a := range got {
		if a.result != audit.Succeeded || a.kind != string(audit.KindGlobal) {
			t.Fatalf("audit row = %+v", a)
		}
	}
	if got[0].desc != "Success (container_registry/harbor)" || got[2].desc != "Success (container_registry/docker)" {
		t.Fatalf("audit descriptions = %q, %q", got[0].desc, got[2].desc)
	}
}

// Enable and disable by anyone but a superadmin are Forbidden, change nothing and leave an
// audit row of the refusal.
func TestAChangeByANonSuperadminIsForbiddenAndLeavesAnAuditRow(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	for name, ctx := range map[string]context.Context{"user": e.user, "monitor": e.mon} {
		before := len(e.audits(t))
		_, err := r.store.Disable(ctx, kind, "harbor")
		wantKind(t, err, errcode.Forbidden)
		_, err = r.store.Enable(ctx, kind, "harbor")
		wantKind(t, err, errcode.Forbidden)
		got := e.audits(t)
		if len(got) != before+2 {
			t.Fatalf("%s: audit rows = %+v", name, got)
		}
		for _, a := range got[before:] {
			if a.result != audit.Refused || !strings.HasSuffix(a.desc, " (container_registry/harbor)") {
				t.Errorf("%s: audit row = %+v", name, a)
			}
		}
	}
	if n := e.stateRows(t); n != 0 {
		t.Fatalf("%d state rows after a refusal", n)
	}
	wantEnabled(t, r, "docker", "harbor", "local")
}

func TestDisablingANonDisableableExtensionIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	_, err := r.store.Disable(e.admin, kind, "local")
	wantKind(t, err, errcode.InvalidInput)
	if n := e.stateRows(t); n != 0 {
		t.Fatalf("%d state rows after the rejection", n)
	}
	got := e.audits(t)
	if len(got) != 1 || got[0].result != audit.Failed || !strings.HasSuffix(got[0].desc, " (container_registry/local)") {
		t.Fatalf("audit rows = %+v", got)
	}
	// Enabling it is a repeat and goes through.
	if _, err := r.store.Enable(e.admin, kind, "local"); err != nil {
		t.Fatal(err)
	}
}

func TestAnUnknownNameIsNotFound(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	for _, enabled := range []bool{true, false} {
		var err error
		if enabled {
			_, err = r.store.Enable(e.admin, kind, "gitlab")
		} else {
			_, err = r.store.Disable(e.admin, kind, "gitlab")
		}
		wantKind(t, err, errcode.NotFound)
	}
	_, err := r.store.Disable(e.admin, "no_such_kind", "docker")
	wantKind(t, err, errcode.NotFound)
	if n := e.stateRows(t); n != 0 {
		t.Fatalf("%d state rows after the rejections", n)
	}
}

// The list of a superadmin and a monitor shows the disabled entity extensions; another
// user's does not.
func TestListsAll(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	for name, want := range map[string]struct {
		ctx context.Context
		all bool
	}{
		"superadmin": {e.admin, true},
		"monitor":    {e.mon, true},
		"user":       {e.user, false},
	} {
		got, err := r.store.ListsAll(want.ctx)
		if err != nil || got != want.all {
			t.Errorf("%s: ListsAll = %v, %v", name, got, err)
		}
	}
	if _, err := r.store.ListsAll(context.Background()); err == nil {
		t.Error("ListsAll without an actor is accepted")
	}
}

// A change notifies once, and a request for the state the entity extension already has
// notifies nobody.
func TestTheSameStateRequestedAgainSendsNoNotification(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	conn := e.listen(t)
	r.runNotifier(t)
	want := func(step string, payloads ...string) {
		t.Helper()
		got := wait(conn, 300*time.Millisecond)
		if !slices.Equal(got, payloads) {
			t.Fatalf("%s: notifications = %v, want %v", step, got, payloads)
		}
	}

	// Enable of an entity extension that has no row is the state it has.
	if _, err := r.store.Enable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	want("enable without a row")

	if _, err := r.store.Disable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	want("first disable", string(kind))
	if _, err := r.store.Disable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	want("repeated disable")

	if _, err := r.store.Enable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	want("enable", string(kind))
	if _, err := r.store.Enable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	want("repeated enable")

	// A refused and a rejected request notify nobody.
	_, _ = r.store.Disable(e.user, kind, "docker")
	_, _ = r.store.Disable(e.admin, kind, "local")
	want("refused and rejected")
}

// Another replica's registry picks up a change through NOTIFY.
func TestAnotherReplicaPicksUpAChangeThroughNotify(t *testing.T) {
	e := newEnv(t)
	a := e.newReplica(t)
	b := e.newReplica(t)
	a.runNotifier(t)
	b.runListener(t)
	// The listener reloads once after it listens: wait for it so the change below is a
	// notification and not that first load.
	eventually(t, "the listener of b listens", func() bool { return listeners(t, e) == 1 })

	if _, err := a.store.Disable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b sees harbor disabled", func() bool { return !b.reg.Enabled("harbor") })
	wantEnabled(t, b, "docker", "local")

	if _, err := a.store.Enable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b sees harbor enabled", func() bool { return b.reg.Enabled("harbor") })
}

// listeners counts the connections that listen on the channel of the states.
func listeners(t *testing.T, e *env) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE query = $1 AND datname = current_database()`, "LISTEN "+entityextstore.Channel).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A row whose name or kind is not registered is ignored.
func TestAStateRowOfAnUnregisteredNameIsIgnored(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_extensions (kind, name, enabled) VALUES
		($1, 'gitlab', false), ('other_kind', 'docker', false), ($1, 'local', false), ($1, 'harbor', false)`, string(kind)); err != nil {
		t.Fatal(err)
	}
	if err := r.store.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	// gitlab and other_kind are not registered, and local cannot be disabled.
	wantEnabled(t, r, "docker", "local")
	if r.reg.Enabled("gitlab") {
		t.Fatal("an unregistered name is enabled")
	}
}

// A lost notification is recovered by the reload at startup, and by the reload after the
// listener connects.
func TestALostNotificationIsRecoveredByTheReload(t *testing.T) {
	e := newEnv(t)
	// The change commits with no notification.
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_extensions (kind, name, enabled) VALUES ($1, 'harbor', false)`, string(kind)); err != nil {
		t.Fatal(err)
	}

	started := e.newReplica(t)
	wantEnabled(t, started, "docker", "harbor", "local")
	if err := started.store.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantEnabled(t, started, "docker", "local")

	connecting := e.newReplica(t)
	connecting.runListener(t)
	eventually(t, "the listener loads the state", func() bool { return !connecting.reg.Enabled("harbor") })
}

func TestNewRejectsMissingDeps(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	if _, err := entityextstore.New(entityextstore.Deps{}); err == nil {
		t.Error("empty deps are accepted")
	}
	if _, err := entityextstore.NewNotifier(nil, 0); err == nil {
		t.Error("a nil db is accepted")
	}
	if _, err := entityextstore.NewNotifier(e.pool, -1); err == nil {
		t.Error("a negative interval is accepted")
	}
	if _, err := entityextstore.NewListener(nil, r.cfg, entityextstore.ListenerOptions{}); err == nil {
		t.Error("a nil store is accepted")
	}
	if _, err := entityextstore.NewListener(r.store, r.cfg, entityextstore.ListenerOptions{ReloadInterval: -1}); err == nil {
		t.Error("a negative reload interval is accepted")
	}
	if _, err := entityextstore.NewListener(r.store, r.cfg, entityextstore.ListenerOptions{ReloadTimeout: -1}); err == nil {
		t.Error("a negative reload timeout is accepted")
	}
	two := entityextstore.Deps{
		Pipeline:   pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: &rbacstore.Gate{}, Audit: recorder{}, Positions: writepos.New()},
		Registries: []entityext.Switchable{newRegistry(t), newRegistry(t)},
		Notifier:   r.notifier,
	}
	if _, err := entityextstore.New(two); err == nil {
		t.Error("two registries of a kind are accepted")
	}
}

// A change whose notification is never sent is applied by the reload of the next tick: the
// notifier does not run, as when its Run stopped with the mark pending or its send failed.
func TestAChangeWithoutANotificationIsAppliedOnTheNextTick(t *testing.T) {
	e := newEnv(t)
	a := e.newReplica(t)
	b := e.newReplica(t)
	b.runListenerEvery(t, 50*time.Millisecond)
	eventually(t, "the listener of b listens", func() bool { return listeners(t, e) == 1 })

	if _, err := a.store.Disable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b sees harbor disabled", func() bool { return !b.reg.Enabled("harbor") })
}

// logs records the messages of the default logger.
type logs struct {
	mu   sync.Mutex
	msgs []string
}

func (l *logs) Enabled(context.Context, slog.Level) bool { return true }

func (l *logs) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.msgs = append(l.msgs, r.Message)
	return nil
}

func (l *logs) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *logs) WithGroup(string) slog.Handler { return l }

func (l *logs) has(msg string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.msgs, func(m string) bool { return strings.HasPrefix(m, msg) })
}

// recordLogs makes the default logger record its messages until the test ends. The tests of
// this package do not run in parallel.
func recordLogs(t *testing.T) *logs {
	t.Helper()
	l := &logs{}
	prev := slog.Default()
	slog.SetDefault(slog.New(l))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return l
}

// A reload that does not return in time fails, and the next tick retries it: the table is
// locked, so the reload waits, and the state is applied after the lock is gone.
func TestAReloadThatHangsTimesOutAndIsRetriedOnTheNextTick(t *testing.T) {
	e := newEnv(t)
	a := e.newReplica(t)
	b := e.newReplica(t)
	a.runNotifier(t)
	if _, err := a.store.Disable(e.admin, kind, "harbor"); err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), `LOCK TABLE entity_extensions IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	logged := recordLogs(t)
	b.runListenerOptions(t, entityextstore.ListenerOptions{ReloadInterval: 50 * time.Millisecond, ReloadTimeout: 50 * time.Millisecond})
	eventually(t, "a reload fails", func() bool { return logged.has("entity extension reload failed") })
	if !b.reg.Enabled("harbor") {
		t.Fatal("b applied a state it could not read")
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b sees harbor disabled", func() bool { return !b.reg.Enabled("harbor") })
	eventually(t, "the reload recovers", func() bool { return logged.has("entity extension reload recovered") })
}

// A name that is not a name is InvalidInput before the write, and leaves no audit row and no
// state row.
func TestAnInvalidNameIsInvalidInputBeforeTheWrite(t *testing.T) {
	e := newEnv(t)
	r := e.newReplica(t)
	for _, name := range []entityext.Name{"a\x00b", "\xff\xfe", "UPPER", "", entityext.Name(strings.Repeat("a", 65))} {
		_, err := r.store.Disable(e.admin, kind, name)
		wantKind(t, err, errcode.InvalidInput)
		_, err = r.store.Enable(e.user, kind, name)
		wantKind(t, err, errcode.InvalidInput)
	}
	if n := e.stateRows(t); n != 0 {
		t.Fatalf("%d state rows", n)
	}
	if got := e.audits(t); len(got) != 0 {
		t.Fatalf("audit rows = %+v", got)
	}
}

// The audit detail is valid text without a NUL character and within its limit, whatever the
// name is.
func TestAuditDetailIsAlwaysStorableText(t *testing.T) {
	for name, in := range map[string]entityext.Name{
		"NUL":                  "a\x00b",
		"invalid UTF-8":        "\xff\xfe",
		"cut inside a rune":    entityext.Name(strings.Repeat("\u00e9", 200)),
		"long and valid":       entityext.Name(strings.Repeat("a", 500)),
		"invalid and too long": entityext.Name(strings.Repeat("\xff", 300)),
	} {
		got := entityextstore.AuditDetail(kind, in)
		if !utf8.ValidString(got) || strings.ContainsRune(got, 0) || len(got) > 140 {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := entityextstore.AuditDetail(kind, "harbor"); got != "container_registry/harbor" {
		t.Errorf("detail = %q", got)
	}
}
