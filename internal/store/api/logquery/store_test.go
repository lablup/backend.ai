package logquerystore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	logquerystore "github.com/lablup/backend.ai/internal/store/api/logquery"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// fakeSources stands for the data source store and records the data sources read.
type fakeSources struct {
	reads []datasourceentity.DataSourceID
	// secretErr is the failure to read the secret, nil for none.
	secretErr error
}

func (f *fakeSources) ConnectionIn(_ context.Context, _ pgx.Tx, id datasourceentity.DataSourceID) (datasource.Connection, bool, error) {
	f.reads = append(f.reads, id)
	return datasource.Connection{ID: id}, true, f.secretErr
}

type env struct {
	t                              *testing.T
	pool                           *pgxpool.Pool
	store                          *logquerystore.Store
	sources                        *fakeSources
	domain                         entity.DomainID
	project                        entity.ProjectID
	owner, member, outsider, admin entity.UserID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	pipe := pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons)}
	sources := &fakeSources{}
	store, err := logquerystore.New(logquerystore.Deps{Pipeline: pipe, Sources: sources, CandidatePage: 2})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, store: store, sources: sources}
	e.domain = seed.NewDomain(t, pool, seed.Domain{})
	e.project = seed.NewProject(t, pool, seed.Project{Domain: e.domain})
	user := func() entity.UserID { return seed.NewUser(t, pool, seed.User{Domain: e.domain}) }
	e.owner, e.member, e.outsider, e.admin = user(), user(), user(), user()
	return e
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(e.t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(e.t.Context(), sql, args...)
		return err
	}); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

// times are the times of a session: a nil started or ended is NULL, a zero created is now.
type times struct {
	created        time.Time
	started, ended *time.Time
}

// session inserts a session of the user in the project.
func (e *env) session(user entity.UserID, at times) entity.SessionID {
	e.t.Helper()
	id := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	if at.created.IsZero() {
		at.created = time.Now()
	}
	state := "running"
	if at.ended != nil {
		state = "terminated"
	}
	e.exec(`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, created_at, started_at, terminated_at)
		VALUES ($1, $2, 'interactive', 0, 1, $3, $4, $5, $9, 'strict', '{}', $9, now(), now(), $6, $7, $8)`,
		id.UUID(), id.UUID().String(), uuid.Must(uuid.NewV7()), e.project.UUID(), user.UUID(), at.created, at.started, at.ended, state)
	if err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(e.t.Context(), tx, id.Runtime(), []entity.RuntimeID{e.project.Runtime(), user.Runtime()})
	}); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// kernel inserts a kernel of the group of the role of the session, with its rank in the session,
// and returns its id.
func (e *env) kernel(session entity.SessionID, role string, rank int, current bool) entity.KernelID {
	e.t.Helper()
	group, id := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture)
		SELECT $1, $2, $3::varchar, 1, 'img', 'x86_64' WHERE NOT EXISTS (SELECT 1 FROM kernel_groups WHERE session_id = $2 AND role = $3::varchar)`,
		group, session.UUID(), role)
	e.exec(`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at, is_current)
		SELECT $1, $2, id, 0, $5, $3::varchar, 'running', now(), now(), $4 FROM kernel_groups WHERE session_id = $2 AND role = $3::varchar`,
		id, session.UUID(), role, current, rank)
	return entity.NewFieldID[entity.KernelKind](id)
}

func (e *env) logSource(name, signal string) datasourceentity.DataSourceID {
	e.t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO data_sources (id, name, signal, kind, is_default) VALUES ($1, $2, $3, 'victorialogs', false)`, id, name, signal)
	return entity.NewID[datasourceentity.Kind](id)
}

// grant gives the user a role of the scope with the READ of entities of the type.
func (e *env) grant(user entity.UserID, scope entity.RuntimeID, on entity.Type) {
	e.t.Helper()
	seed.NewRole(e.t, e.pool, seed.Role{Scope: scope, Grants: []seed.Grant{{On: on, Perm: rbac.PermissionRead}}, Users: []entity.UserID{user}})
}

// share gives the user the READ of one session, as a share of it does.
func (e *env) share(user entity.UserID, session entity.SessionID) {
	e.t.Helper()
	e.grant(user, user.Runtime(), entity.SessionKind{}.Type())
	if err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(e.t.Context(), tx, graph.Link{Scope: user.Runtime(), Entity: session.Runtime()}, rbac.PermissionRead)
	}); err != nil {
		e.t.Fatal(err)
	}
}

func as(user entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func (e *env) authorize(ctx context.Context, req sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error) {
	if req.MaxSessions == 0 {
		req.MaxSessions = 200
	}
	if req.MaxScanned == 0 {
		req.MaxScanned = 10000
	}
	return e.store.AuthorizeSessionLogs(ctx, req)
}

// scopes are the user, project and domain scopes that hold the sessions of owner.
func (e *env) scopes() []sessionlog.Scope {
	return []sessionlog.Scope{
		{Kind: sessionlog.ScopeUser, ID: e.owner.UUID()},
		{Kind: sessionlog.ScopeProject, ID: e.project.UUID()},
		{Kind: sessionlog.ScopeDomain, ID: e.domain.UUID()},
	}
}

func wantCode(t *testing.T, err error, want string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != want {
		t.Fatalf("err = %v, want the error code %s", err, want)
	}
}

func TestSessionScope(t *testing.T) {
	e := newEnv(t)
	created, ended := time.Now().Add(-3*time.Hour).Truncate(time.Microsecond), time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	// A restarted session: started_at is that of the last run.
	started := created.Add(time.Hour)
	done := e.session(e.owner, times{created: created, started: &started, ended: &ended})
	// Two generations, the worker group first in the ranks of the session.
	e.kernel(done, "worker", 0, false)
	old := e.kernel(done, "main", 1, false)
	e.kernel(done, "worker", 0, true)
	current := e.kernel(done, "main", 1, true)
	pending := e.session(e.owner, times{created: created})
	e.share(e.member, done)
	scope := func(id uuid.UUID) sessionlog.Request {
		return sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeSession, ID: id}}
	}

	got, err := e.authorize(as(e.member, rbac.User), scope(done.UUID()))
	if err != nil || got.Grant.Partial || got.Grant.Defaults == nil {
		t.Fatalf("got = %+v, %v", got, err)
	}
	d := got.Grant.Defaults
	if len(d.MainKernels) != 2 || !slices.Contains(d.MainKernels, old) || !slices.Contains(d.MainKernels, current) {
		t.Fatalf("main kernels = %v, want %v and %v", d.MainKernels, old, current)
	}
	if !d.CreatedAt.Equal(created) || d.EndedAt == nil || !d.EndedAt.Equal(ended) {
		t.Fatalf("times = %v %v", d.CreatedAt, d.EndedAt)
	}
	got, err = e.authorize(as(e.admin, rbac.Superadmin), scope(pending.UUID()))
	if err != nil || got.Grant.Defaults == nil || !got.Grant.Defaults.CreatedAt.Equal(created) || got.Grant.Defaults.EndedAt != nil {
		t.Fatalf("a session not started: %+v, %v", got.Grant.Defaults, err)
	}

	got, err = e.authorize(as(e.admin, rbac.Superadmin), scope(uuid.Must(uuid.NewV7())))
	if err != nil || got.Grant.Defaults == nil || len(got.Grant.Defaults.MainKernels) != 0 {
		t.Fatalf("a session that does not exist: %+v, %v", got.Grant.Defaults, err)
	}

	e.logSource("logs", "log")
	e.sources.reads = nil
	for _, id := range []uuid.UUID{pending.UUID(), uuid.Must(uuid.NewV7())} {
		_, err := e.authorize(as(e.member, rbac.User), scope(id))
		wantCode(t, err, "session_read_forbidden")
	}
	if len(e.sources.reads) != 0 {
		t.Fatalf("a refused query read %v", e.sources.reads)
	}
}

func TestDeploymentScope(t *testing.T) {
	e := newEnv(t)
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id.Runtime(), []entity.RuntimeID{e.project.Runtime()})
	}); err != nil {
		t.Fatal(err)
	}
	e.grant(e.member, e.project.Runtime(), entity.DeploymentKind{}.Type())
	req := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeDeployment, ID: id.UUID()}}

	got, err := e.authorize(as(e.member, rbac.User), req)
	if err != nil || got.Grant.Partial || got.Grant.Defaults != nil {
		t.Fatalf("got = %+v, %v", got, err)
	}
	_, err = e.authorize(as(e.outsider, rbac.User), req)
	wantCode(t, err, "deployment_read_forbidden")
}

func TestUserProjectAndDomainScopes(t *testing.T) {
	e := newEnv(t)
	var all []entity.SessionID
	for range 5 {
		all = append(all, e.session(e.owner, times{}))
	}
	long := time.Now().Add(-48 * time.Hour)
	ended := long.Add(time.Hour)
	past := e.session(e.owner, times{created: long, ended: &ended})
	for _, id := range []entity.SessionID{all[0], all[1], all[2], past} {
		e.share(e.member, id)
	}
	for _, s := range []entity.RuntimeID{e.owner.Runtime(), e.project.Runtime(), e.domain.Runtime()} {
		e.grant(e.admin, s, entity.SessionKind{}.Type())
	}
	shared := []entity.SessionID{all[0], all[1], all[2], past}
	since := time.Now().Add(-time.Hour)
	for _, scope := range e.scopes() {
		t.Run(string(scope.Kind), func(t *testing.T) {
			// The READ of sessions of the scope allows the whole scope.
			got, err := e.authorize(as(e.admin, rbac.User), sessionlog.Request{Scope: scope, MaxSessions: 1, MaxScanned: 1})
			if err != nil || got.Grant.Partial || len(got.Grant.Sessions) != 0 {
				t.Fatalf("allowed: %+v, %v", got.Grant, err)
			}
			// Some sessions: their ids, ended ones included.
			got, err = e.authorize(as(e.member, rbac.User), sessionlog.Request{Scope: scope})
			if err != nil || !got.Grant.Partial || !sameIDs(got.Grant.Sessions, shared) {
				t.Fatalf("partial: %+v, %v", got.Grant, err)
			}
			got, err = e.authorize(as(e.member, rbac.User), sessionlog.Request{Scope: scope, Since: &since})
			if err != nil || !sameIDs(got.Grant.Sessions, shared[:3]) {
				t.Fatalf("since: %+v, %v", got.Grant, err)
			}
			until := long.Add(time.Minute)
			got, err = e.authorize(as(e.member, rbac.User), sessionlog.Request{Scope: scope, Until: &until})
			if err != nil || !sameIDs(got.Grant.Sessions, []entity.SessionID{past}) {
				t.Fatalf("until: %+v, %v", got.Grant, err)
			}
			// No readable session is not a refusal.
			got, err = e.authorize(as(e.outsider, rbac.User), sessionlog.Request{Scope: scope})
			if err != nil || !got.Grant.Partial || len(got.Grant.Sessions) != 0 {
				t.Fatalf("none: %+v, %v", got.Grant, err)
			}
			missing := sessionlog.Scope{Kind: scope.Kind, ID: uuid.Must(uuid.NewV7())}
			got, err = e.authorize(as(e.outsider, rbac.User), sessionlog.Request{Scope: missing})
			if err != nil || !got.Grant.Partial || len(got.Grant.Sessions) != 0 {
				t.Fatalf("missing: %+v, %v", got.Grant, err)
			}
			// As many as the limit pass, one more is refused.
			if _, err := e.authorize(as(e.member, rbac.User), sessionlog.Request{Scope: scope, MaxSessions: 4}); err != nil {
				t.Fatal(err)
			}
			_, err = e.authorize(as(e.member, rbac.User), sessionlog.Request{Scope: scope, MaxSessions: 3})
			wantCode(t, err, "session-log_read_bad-request")
			_, err = e.authorize(as(e.outsider, rbac.User), sessionlog.Request{Scope: scope, MaxScanned: 5})
			wantCode(t, err, "session-log_read_bad-request")
		})
	}
}

func sameIDs(got, want []entity.SessionID) bool {
	return len(got) == len(want) && !slices.ContainsFunc(want, func(id entity.SessionID) bool { return !slices.Contains(got, id) })
}

// sessionless inserts a deployment of owner in the project with a replica without a session.
func (e *env) sessionless(owner entity.UserID) entity.DeploymentID {
	e.t.Helper()
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	e.exec(`INSERT INTO deployments (id, name, owner_id, domain_id, project_id, resource_group_id, desired_state, state, state_changed_at, replica_count, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'ready', 'ready', now(), 1, now())`,
		id.UUID(), id.UUID().String(), owner.UUID(), e.domain.UUID(), e.project.UUID(), uuid.Must(uuid.NewV7()))
	e.exec(`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
		VALUES (gen_random_uuid(), $1, gen_random_uuid(), gen_random_uuid(), 'running', now(), 'active', gen_random_uuid()::text)`, id.UUID())
	if err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(e.t.Context(), tx, id.Runtime(), []entity.RuntimeID{e.project.Runtime()})
	}); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// The lines of the replicas without a session of a project are decided by the READ of
// deployments, apart from the sessions.
func TestReplicasWithoutASession(t *testing.T) {
	e := newEnv(t)
	shared := e.sessionless(e.owner)
	e.sessionless(e.owner)
	e.grant(e.admin, e.project.Runtime(), entity.SessionKind{}.Type())
	e.grant(e.outsider, e.project.Runtime(), entity.DeploymentKind{}.Type())
	e.grant(e.member, e.member.Runtime(), entity.DeploymentKind{}.Type())
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: e.member.Runtime(), Entity: shared.Runtime()}, rbac.PermissionRead)
	}); err != nil {
		t.Fatal(err)
	}
	req := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: e.project.UUID()}}

	// Every session and no deployment.
	got, err := e.authorize(as(e.admin, rbac.User), req)
	if err != nil || got.Grant.Partial || !got.Grant.PartialDeployments || len(got.Grant.Deployments) != 0 {
		t.Fatalf("every session = %+v, %v", got.Grant, err)
	}
	// Every deployment and no session.
	got, err = e.authorize(as(e.outsider, rbac.User), req)
	if err != nil || !got.Grant.Partial || got.Grant.PartialDeployments {
		t.Fatalf("every deployment = %+v, %v", got.Grant, err)
	}
	// One deployment.
	got, err = e.authorize(as(e.member, rbac.User), req)
	if err != nil || !got.Grant.PartialDeployments || !slices.Equal(got.Grant.Deployments, []entity.DeploymentID{shared}) {
		t.Fatalf("one deployment = %+v, %v", got.Grant, err)
	}
}

func TestGlobalScope(t *testing.T) {
	e := newEnv(t)
	req := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeGlobal}}
	for _, role := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor} {
		got, err := e.authorize(as(e.admin, role), req)
		if err != nil || got.Grant.Partial {
			t.Fatalf("%v: %+v, %v", role, got.Grant, err)
		}
	}
	e.logSource("logs", "log")
	e.sources.reads = nil
	_, err := e.authorize(as(e.owner, rbac.User), req)
	wantCode(t, err, "session-log_read_forbidden")
	if len(e.sources.reads) != 0 {
		t.Fatalf("a refused query read %v", e.sources.reads)
	}
}

// Every log data source is read, the one a node sent to before included.
func TestLogDataSources(t *testing.T) {
	e := newEnv(t)
	admin := as(e.admin, rbac.Superadmin)
	req := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeGlobal}}
	ids := func() []datasourceentity.DataSourceID {
		got, err := e.authorize(admin, req)
		if err != nil {
			t.Fatal(err)
		}
		var out []datasourceentity.DataSourceID
		for _, s := range got.Sources {
			out = append(out, s.Connection.ID)
		}
		return out
	}
	if got := ids(); len(got) != 0 {
		t.Fatalf("no data source: %v", got)
	}
	before, after := e.logSource("before", "log"), e.logSource("after", "log")
	e.logSource("metrics", "metric")
	agent := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO agent_data_sources (agent_id, signal, data_source_id) VALUES ($1, 'log', $2)`, agent, before.UUID())
	e.exec(`UPDATE agent_data_sources SET data_source_id = $2 WHERE agent_id = $1`, agent, after.UUID())
	if got := ids(); len(got) != 2 || !slices.Contains(got, before) || !slices.Contains(got, after) {
		t.Fatalf("data sources = %v, want %v and %v", got, before, after)
	}
	e.sources.secretErr = errors.New("no key")
	got, err := e.authorize(admin, req)
	if err != nil || len(got.Sources) != 2 || !errors.Is(got.Sources[0].Err, errcode.Unavailable) {
		t.Fatalf("a secret that cannot be read: %+v, %v", got.Sources, err)
	}
}

// The stored output of a kernel is read for the session of the kernel only, after the decision
// allows it. With one, no log data source is read.
func TestStoredOutputs(t *testing.T) {
	e := newEnv(t)
	done := e.session(e.owner, times{})
	old := e.kernel(done, "main", 1, false)
	worker := e.kernel(done, "worker", 0, true)
	current := e.kernel(done, "main", 1, true)
	other := e.session(e.owner, times{})
	foreign := e.kernel(other, "main", 0, true)
	bare := e.session(e.owner, times{})
	e.kernel(bare, "main", 0, true)
	for id, out := range map[entity.KernelID]string{old: "old\n", worker: "worker\n", current: "current\n", foreign: "foreign\n"} {
		e.exec(`UPDATE kernels SET container_log = $2 WHERE id = $1`, id.UUID(), []byte(out))
	}
	e.share(e.member, done)
	e.share(e.member, bare)
	e.logSource("logs", "log")
	read := func(user entity.UserID, session entity.SessionID, kernels ...entity.KernelID) (datasource.DecidedSources[sessionlog.Grant], error) {
		e.sources.reads = nil
		return e.authorize(as(user, rbac.User), sessionlog.Request{
			Scope: sessionlog.Scope{Kind: sessionlog.ScopeSession, ID: session.UUID()}, Kernels: kernels,
		})
	}
	outputs := func(logs []sessionlog.StoredLog) []string {
		var out []string
		for _, l := range logs {
			out = append(out, string(l.Content))
		}
		return out
	}

	for _, c := range []struct {
		name    string
		session entity.SessionID
		kernels []entity.KernelID
		want    []string
	}{
		{"the main kernels", done, nil, []string{"old\n", "current\n"}},
		{"the kernels of the input", done, []entity.KernelID{worker, foreign}, []string{"worker\n"}},
		{"a kernel of another session", done, []entity.KernelID{foreign}, nil},
		{"no stored output", bare, nil, nil},
	} {
		got, err := read(e.member, c.session, c.kernels...)
		if err != nil || !slices.Equal(outputs(got.Grant.Stored), c.want) {
			t.Errorf("%s: got %q, %v, want %q", c.name, outputs(got.Grant.Stored), err, c.want)
		}
		if read := len(e.sources.reads) != 0; read != (c.want == nil) {
			t.Errorf("%s: the data sources read is %v", c.name, read)
		}
	}

	// The main kernels hold 12 bytes: over the limit two are refused and one is read.
	limited := func(kernels ...entity.KernelID) (datasource.DecidedSources[sessionlog.Grant], error) {
		return e.authorize(as(e.member, rbac.User), sessionlog.Request{
			Scope: sessionlog.Scope{Kind: sessionlog.ScopeSession, ID: done.UUID()}, Kernels: kernels, MaxStoredBytes: 3,
		})
	}
	_, err := limited()
	wantCode(t, err, "session-log_read_bad-request")
	one, err := limited(current)
	if err != nil || !slices.Equal(outputs(one.Grant.Stored), []string{"current\n"}) {
		t.Errorf("one kernel over the limit: got %q, %v", outputs(one.Grant.Stored), err)
	}

	got, err := read(e.outsider, done)
	wantCode(t, err, "session_read_forbidden")
	if len(got.Grant.Stored) != 0 {
		t.Errorf("a refused query read %q", outputs(got.Grant.Stored))
	}
}

// The targets of the replicas of a query are the session of one that runs as a session and the
// runtime id of one that runs without, and the lines of both tell their replica back.
func TestReplicasOfQueriesAndLines(t *testing.T) {
	e := newEnv(t)
	deployment, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	replica := func(runtime *string) replicagroup.ReplicaID {
		id := entity.NewID[replicagroup.ReplicaKind](uuid.Must(uuid.NewV7()))
		e.exec(`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES ($1, $2, $3, gen_random_uuid(), 'running', now(), 'active', $4)`, id.UUID(), deployment, group, runtime)
		return id
	}
	pod := "pod-1"
	sessionless, served, pending := replica(&pod), replica(nil), replica(nil)
	session := e.session(e.owner, times{})
	e.exec(`UPDATE sessions SET replica_id = $2 WHERE id = $1`, session.UUID(), served.UUID())
	other := e.session(e.owner, times{})

	unknown := entity.NewID[replicagroup.ReplicaKind](uuid.Must(uuid.NewV7()))
	req := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeGlobal},
		Replicas: []replicagroup.ReplicaID{sessionless, served, pending, unknown}}
	got, err := e.authorize(as(e.admin, rbac.Superadmin), req)
	if err != nil || got.Grant.Replicas == nil || !slices.Equal(got.Grant.Replicas.Sessions, []entity.SessionID{session}) ||
		!slices.Equal(got.Grant.Replicas.RuntimeIDs, []string{pod}) {
		t.Fatalf("targets = %+v, %v", got.Grant.Replicas, err)
	}
	req.Replicas = []replicagroup.ReplicaID{unknown}
	got, err = e.authorize(as(e.admin, rbac.Superadmin), req)
	if err != nil || got.Grant.Replicas == nil || len(got.Grant.Replicas.Sessions) != 0 || len(got.Grant.Replicas.RuntimeIDs) != 0 {
		t.Fatalf("unknown = %+v, %v", got.Grant.Replicas, err)
	}

	key := sessionlog.PodKey{Group: entity.NewID[replicagroup.ReplicaGroupKind](group), RuntimeID: pod}
	elsewhere := sessionlog.PodKey{Group: entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7())), RuntimeID: pod}
	keys := sessionlog.LineKeys{Sessions: []entity.SessionID{session, other}, Pods: []sessionlog.PodKey{key, elsewhere}}
	global := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeGlobal}}
	found, err := e.store.ReplicasOfLines(as(e.admin, rbac.Superadmin), global, keys)
	if err != nil || len(found.Sessions) != 1 || found.Sessions[session] != served ||
		len(found.Pods) != 1 || found.Pods[key] != sessionless {
		t.Fatalf("found = %+v, %v", found, err)
	}
	found, err = e.store.ReplicasOfLines(as(e.admin, rbac.Superadmin), global, sessionlog.LineKeys{Pods: []sessionlog.PodKey{key}})
	if err != nil || found.Pods[key] != sessionless {
		t.Fatalf("pods only = %+v, %v", found, err)
	}

	// A refused decision reads nothing.
	for _, c := range []struct {
		kind sessionlog.ScopeKind
		code string
	}{
		{sessionlog.ScopeGlobal, "session-log_read_forbidden"},
		{sessionlog.ScopeSession, "session_read_forbidden"},
		{sessionlog.ScopeDeployment, "deployment_read_forbidden"},
	} {
		req := sessionlog.Request{Scope: sessionlog.Scope{Kind: c.kind, ID: session.UUID()}}
		_, err := e.store.ReplicasOfLines(as(e.outsider, rbac.User), req, keys)
		wantCode(t, err, c.code)
	}
	// A scope that narrows leaves out what is not readable: here one session of the project is,
	// and no deployment.
	e.share(e.member, session)
	scoped := sessionlog.Request{Scope: sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: e.project.UUID()},
		MaxSessions: 200, MaxScanned: 10000}
	found, err = e.store.ReplicasOfLines(as(e.member, rbac.User), scoped, keys)
	if err != nil || len(found.Sessions) != 1 || found.Sessions[session] != served || len(found.Pods) != 0 {
		t.Fatalf("some sessions = %+v, %v", found, err)
	}
	// A user that reads some deployments gets the replicas without a session of those.
	readable, hidden := e.sessionless(e.owner), e.sessionless(e.owner)
	e.grant(e.member, e.member.Runtime(), entity.DeploymentKind{}.Type())
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: e.member.Runtime(), Entity: readable.Runtime()}, rbac.PermissionRead)
	}); err != nil {
		t.Fatal(err)
	}
	podOf := func(deployment entity.DeploymentID) (sessionlog.PodKey, replicagroup.ReplicaID) {
		var id, groupID uuid.UUID
		var runtime string
		if err := e.pool.QueryRow(t.Context(), `SELECT id, replica_group_id, runtime_id FROM replicas WHERE deployment_id = $1`,
			deployment.UUID()).Scan(&id, &groupID, &runtime); err != nil {
			t.Fatal(err)
		}
		return sessionlog.PodKey{Group: entity.NewID[replicagroup.ReplicaGroupKind](groupID), RuntimeID: runtime},
			entity.NewID[replicagroup.ReplicaKind](id)
	}
	readablePod, readableReplica := podOf(readable)
	hiddenPod, _ := podOf(hidden)
	found, err = e.store.ReplicasOfLines(as(e.member, rbac.User), scoped,
		sessionlog.LineKeys{Pods: []sessionlog.PodKey{readablePod, hiddenPod}})
	if err != nil || len(found.Pods) != 1 || found.Pods[readablePod] != readableReplica {
		t.Fatalf("some deployments = %+v, %v", found, err)
	}
	found, err = e.store.ReplicasOfLines(as(e.outsider, rbac.User), scoped, keys)
	if err != nil || len(found.Sessions) != 0 || len(found.Pods) != 0 {
		t.Fatalf("nothing readable = %+v, %v", found, err)
	}
}
