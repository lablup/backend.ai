package metricquerystore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	metricquerystore "github.com/lablup/backend.ai/internal/store/api/metricquery"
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
	t    *testing.T
	pool interface {
		Begin(context.Context) (pgx.Tx, error)
		QueryRow(context.Context, string, ...any) pgx.Row
	}
	store                          *metricquerystore.Store
	env                            pipeline.Env
	sources                        *fakeSources
	domain, project, group         uuid.UUID
	owner, member, outsider, admin uuid.UUID
	source                         uuid.UUID
}

func (e *env) scan(sql string, args ...any) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&id); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// tx runs the statements of one transaction with the foreign keys off.
func (e *env) tx(fn func(pgx.Tx) error) {
	e.t.Helper()
	if err := pgx.BeginFunc(e.t.Context(), e.pool, fn); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) newUser(name string) uuid.UUID {
	e.t.Helper()
	e.tx(func(tx pgx.Tx) error {
		_, err := tx.Exec(e.t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ($1, 0, 0, 0, 0)`, name)
		return err
	})
	id := e.scan(`WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp RETURNING id`, name, e.domain)
	e.provision(entity.NewID[entity.UserKind](id).Runtime())
	return id
}

func (e *env) provision(id entity.RuntimeID, scopes ...entity.RuntimeID) {
	e.t.Helper()
	e.tx(func(tx pgx.Tx) error {
		if len(scopes) == 0 {
			return graph.New().ProvisionGlobal(e.t.Context(), tx, id)
		}
		return graph.New().ProvisionIn(e.t.Context(), tx, id, scopes)
	})
}

// session inserts a session of the user in the project with one kernel on each agent.
func (e *env) session(user uuid.UUID, agents ...uuid.UUID) entity.SessionID {
	e.t.Helper()
	id, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.tx(func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, terminated_at)
			VALUES ($1, $5, 'interactive', 0, 1, $2, $3, $4, 'terminated', 'strict', '{}', 'terminated', now(), now(), now())`, id, e.group, e.project, user, id.String()); err != nil {
			return err
		}
		for i, agent := range agents {
			if _, err := tx.Exec(ctx, `INSERT INTO kernels (session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at, terminated_at)
				VALUES ($1, $2, $3, $4, 0, 'main', 'terminated', now(), now(), now())`, id, group, agent, i); err != nil {
				return err
			}
		}
		return nil
	})
	sid := entity.NewID[entity.SessionKind](id)
	e.provision(sid.Runtime(), entity.NewID[entity.ProjectKind](e.project).Runtime(), entity.NewID[entity.UserKind](user).Runtime())
	return sid
}

func (e *env) agent(name string, source *uuid.UUID) uuid.UUID {
	e.t.Helper()
	id := e.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ($1, $2, '1', 'x86_64') RETURNING id`, name, e.group)
	if source != nil {
		e.scan(`INSERT INTO agent_data_sources (agent_id, signal, data_source_id) VALUES ($1, 'metric', $2) RETURNING agent_id`, id, *source)
	}
	return id
}

// as returns the context of the user with the role, holding the READ of sessions in the scope
// for each of the scopes.
func (e *env) as(user uuid.UUID, role rbac.SystemRole, scopes ...entity.RuntimeID) context.Context {
	e.t.Helper()
	for _, s := range scopes {
		id := e.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (gen_random_uuid()::text, 'custom', 'ready', $1, $2) RETURNING id`, string(s.Type), s.UUID)
		e.scan(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'session', $2, true) RETURNING role_id`, id, int16(rbac.PermissionRead))
		e.scan(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2) RETURNING role_id`, user, id)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](user), Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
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
	store, err := metricquerystore.New(metricquerystore.Deps{Pipeline: pipe, Sources: sources})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, store: store, env: pipe, sources: sources}
	e.domain = e.scan(`INSERT INTO domains (name, state) VALUES ('home', 'ready') RETURNING id`)
	e.provision(entity.NewID[entity.DomainKind](e.domain).Runtime())
	e.tx(func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
		return err
	})
	e.project = e.scan(`INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id) VALUES ('p', '{}', '{}', 'pp', 'general', $1) RETURNING id`, e.domain)
	e.provision(entity.NewID[entity.ProjectKind](e.project).Runtime())
	profile := e.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	e.group = e.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	e.source = e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('default', 'metric', 'prometheus', true) RETURNING id`)
	e.owner, e.member, e.outsider, e.admin = e.newUser("owner"), e.newUser("member"), e.newUser("outsider"), e.newUser("admin")
	return e
}

// authorize fills the time and the limits of the service into the request.
func (e *env) authorize(ctx context.Context, req sessionmetric.Request) (sessionmetric.Grant, error) {
	if req.From.IsZero() {
		req.From, req.To = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	}
	if req.MaxSessions == 0 {
		req.MaxSessions, req.MaxScanned = 200, 10000
	}
	got, err := e.store.AuthorizeSessions(ctx, req)
	if err == nil && got.Source.Connection.ID != got.Grant.DataSource {
		e.t.Fatalf("the connection is of %s, the grant of %s", got.Source.Connection.ID.UUID(), got.Grant.DataSource.UUID())
	}
	return got.Grant, err
}

func (e *env) projectScope() sessionmetric.Scope {
	return sessionmetric.Scope{Kind: sessionmetric.ScopeProject, ID: e.project}
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	if got, ok := errcode.KindOf(err); !ok || got != kind {
		t.Fatalf("err = %v, want %s", err, kind)
	}
}

func TestAuthorizeScopes(t *testing.T) {
	e := newEnv(t)
	mine := e.session(e.member)
	e.session(e.owner)
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	user := entity.NewID[entity.UserKind](e.member).Runtime()

	whole, err := e.authorize(e.as(e.owner, rbac.User, project), sessionmetric.Request{Scope: e.projectScope()})
	if err != nil || whole.Partial || whole.DataSource.UUID() != e.source {
		t.Fatalf("whole = %+v, %v", whole, err)
	}

	// The roles of the own user scope reach the own sessions of the project only.
	member := e.as(e.member, rbac.User, user)
	for _, scope := range []sessionmetric.Scope{e.projectScope(), {Kind: sessionmetric.ScopeDomain, ID: e.domain}} {
		part, err := e.authorize(member, sessionmetric.Request{Scope: scope})
		if err != nil || !part.Partial || !slices.Equal(part.Sessions, []entity.SessionID{mine}) {
			t.Fatalf("%s: part = %+v, %v", scope.Kind, part, err)
		}
	}

	// Nothing readable is a partial grant with no session, the same for a scope that does not
	// exist.
	for _, scope := range []sessionmetric.Scope{e.projectScope(), {Kind: sessionmetric.ScopeProject, ID: uuid.Must(uuid.NewV7())}} {
		got, err := e.authorize(e.as(e.outsider, rbac.User), sessionmetric.Request{Scope: scope})
		if err != nil || !got.Partial || len(got.Sessions) != 0 {
			t.Fatalf("outsider = %+v, %v", got, err)
		}
	}
	_, err = e.authorize(e.as(e.outsider, rbac.User), sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeSession, ID: mine.UUID()}})
	wantKind(t, err, errcode.Forbidden)

	for _, scope := range []sessionmetric.Scope{
		{Kind: sessionmetric.ScopeAgent, ID: uuid.Must(uuid.NewV7())},
		{Kind: sessionmetric.ScopeResourceGroup, ID: e.group},
		{Kind: sessionmetric.ScopeGlobal},
	} {
		_, err := e.authorize(e.as(e.owner, rbac.User), sessionmetric.Request{Scope: scope})
		wantKind(t, err, errcode.Forbidden)
		for _, role := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor} {
			if _, err := e.authorize(e.as(e.admin, role), sessionmetric.Request{Scope: scope}); err != nil {
				t.Fatalf("%s as %v: %v", scope.Kind, role, err)
			}
		}
	}
}

func TestAuthorizeDataSource(t *testing.T) {
	e := newEnv(t)
	other := e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('other', 'metric', 'prometheus', false) RETURNING id`)
	linked, unlinked := e.agent("linked", &other), e.agent("unlinked", nil)
	one, two := e.session(e.owner, linked), e.session(e.owner, linked, unlinked)
	admin := e.as(e.admin, rbac.Superadmin)
	ofSession := func(id entity.SessionID, asked *datasourceentity.DataSourceID) (sessionmetric.Grant, error) {
		return e.authorize(admin, sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeSession, ID: id.UUID()}, DataSource: asked})
	}

	got, err := ofSession(one, nil)
	if err != nil || got.DataSource.UUID() != other {
		t.Fatalf("got = %+v, %v", got, err)
	}
	_, err = ofSession(two, nil)
	wantKind(t, err, errcode.InvalidInput)
	def := entity.NewID[datasourceentity.Kind](e.source)
	_, err = ofSession(one, &def)
	wantKind(t, err, errcode.InvalidInput)

	missing := entity.NewID[datasourceentity.Kind](uuid.Must(uuid.NewV7()))
	_, err = e.authorize(admin, sessionmetric.Request{Scope: e.projectScope(), DataSource: &missing})
	wantKind(t, err, errcode.NotFound)
	e.scan(`UPDATE data_sources SET is_default = false WHERE id = $1 RETURNING id`, e.source)
	_, err = e.authorize(admin, sessionmetric.Request{Scope: e.projectScope()})
	wantKind(t, err, errcode.Unavailable)
}

// The sessions a user reads one by one are those that lived in the time of the query, up to one
// over the maximum; a scope with more sessions than are scanned is rejected.
func TestAuthorizeBoundsTheSessions(t *testing.T) {
	e := newEnv(t)
	user := entity.NewID[entity.UserKind](e.member).Runtime()
	member := e.as(e.member, rbac.User, user)
	now := time.Now()
	lived := func(id entity.SessionID, from, to time.Time) {
		e.scan(`UPDATE sessions SET created_at = $2, terminated_at = $3 WHERE id = $1 RETURNING id`, id.UUID(), from, to)
	}
	since, until := now.Add(-2*time.Hour), now.Add(-time.Hour)
	atStart, atEnd, before, after := e.session(e.member), e.session(e.member), e.session(e.member), e.session(e.member)
	lived(atStart, since.Add(-time.Hour), since)
	lived(atEnd, until, now)
	lived(before, since.Add(-time.Hour), since.Add(-time.Second))
	lived(after, until.Add(time.Second), now)
	req := sessionmetric.Request{Scope: e.projectScope(), From: since, To: until, MaxSessions: 200, MaxScanned: 10000}
	got, err := e.authorize(member, req)
	if err != nil || len(got.Sessions) != 2 || !slices.Contains(got.Sessions, atStart) || !slices.Contains(got.Sessions, atEnd) {
		t.Fatalf("got = %+v, %v, want the sessions at both ends", got, err)
	}

	for range 199 {
		e.session(e.member)
	}
	for _, want := range []int{200, 201} {
		if want == 201 {
			e.session(e.member)
			e.session(e.member)
		}
		all := sessionmetric.Request{Scope: e.projectScope(), From: now.Add(-24 * time.Hour), To: now.Add(time.Hour), MaxSessions: 200, MaxScanned: 10000}
		if want == 200 {
			all.From, all.To = now.Add(-30*time.Minute), now.Add(time.Hour)
			// atEnd ran until now.
			lived(atEnd, since, since)
		}
		got, err := e.authorize(member, all)
		if err != nil || len(got.Sessions) != min(want, 201) {
			t.Fatalf("sessions = %d, %v, want %d", len(got.Sessions), err, want)
		}
	}

	few := sessionmetric.Request{Scope: e.projectScope(), From: now.Add(-30 * time.Minute), To: now.Add(time.Hour), MaxSessions: 200, MaxScanned: 10}
	_, err = e.authorize(e.as(e.outsider, rbac.User), few)
	wantKind(t, err, errcode.InvalidInput)
}

func TestAuthorizeDeploymentAndUserScopes(t *testing.T) {
	e := newEnv(t)
	other := e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('other', 'metric', 'prometheus', false) RETURNING id`)
	linked, unlinked := e.agent("linked", &other), e.agent("unlinked", nil)
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	deployment := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	e.provision(deployment.Runtime(), project)
	replicate := func(id entity.SessionID) {
		replica := uuid.Must(uuid.NewV7())
		e.tx(func(tx pgx.Tx) error {
			ctx := t.Context()
			if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
				VALUES ($1, $2, $3, $4, 'running', now(), 'active')`, replica, deployment.UUID(), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE sessions SET replica_id = $2 WHERE id = $1`, id.UUID(), replica)
			return err
		})
	}
	mine := e.session(e.member, linked)
	replicate(mine)
	scope := sessionmetric.Scope{Kind: sessionmetric.ScopeDeployment, ID: deployment.UUID()}
	reader := e.as(e.owner, rbac.User)
	_, err := e.authorize(reader, sessionmetric.Request{Scope: scope})
	wantKind(t, err, errcode.Forbidden)
	grant := e.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (gen_random_uuid()::text, 'custom', 'ready', 'project', $1) RETURNING id`, e.project)
	e.scan(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'deployment', $2, true) RETURNING role_id`, grant, int16(rbac.PermissionRead))
	e.scan(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2) RETURNING role_id`, e.owner, grant)
	got, err := e.authorize(reader, sessionmetric.Request{Scope: scope})
	if err != nil || got.DataSource.UUID() != other {
		t.Fatalf("got = %+v, %v", got, err)
	}
	second := e.session(e.member, unlinked)
	replicate(second)
	_, err = e.authorize(reader, sessionmetric.Request{Scope: scope})
	wantKind(t, err, errcode.InvalidInput)
	// A kernel that ended before the time of the query does not count.
	e.scan(`UPDATE kernels SET created_at = now() - interval '3 days', terminated_at = now() - interval '2 days' WHERE session_id = $1 RETURNING id`, second.UUID())
	if got, err = e.authorize(reader, sessionmetric.Request{Scope: scope}); err != nil || got.DataSource.UUID() != other {
		t.Fatalf("after the old kernel: %+v, %v", got, err)
	}

	// No node in the time of the query: the data source of the request, else the default one.
	long := sessionmetric.Request{Scope: scope, From: time.Now().Add(-30 * 24 * time.Hour), To: time.Now().Add(-20 * 24 * time.Hour), MaxSessions: 200, MaxScanned: 10}
	if got, err := e.authorize(reader, long); err != nil || got.DataSource.UUID() != e.source {
		t.Fatalf("no kernel: %+v, %v", got, err)
	}
	ofNode := entity.NewID[datasourceentity.Kind](other)
	long.DataSource = &ofNode
	if got, err := e.authorize(reader, long); err != nil || got.DataSource != ofNode {
		t.Fatalf("no kernel, asked: %+v, %v", got, err)
	}
	// The retention removed the kernel rows: the deployment on X still takes X.
	e.tx(func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `DELETE FROM kernels WHERE session_id = ANY($1)`, []uuid.UUID{mine.UUID(), second.UUID()})
		return err
	})
	if got, err := e.authorize(reader, sessionmetric.Request{Scope: scope, DataSource: &ofNode}); err != nil || got.DataSource != ofNode {
		t.Fatalf("no kernel rows: %+v, %v", got, err)
	}
	e.scan(`UPDATE data_sources SET is_default = false WHERE id = $1 RETURNING id`, e.source)
	_, err = e.authorize(reader, sessionmetric.Request{Scope: scope})
	wantKind(t, err, errcode.Unavailable)
	e.scan(`UPDATE data_sources SET is_default = true WHERE id = $1 RETURNING id`, e.source)

	// The user scope: the own sessions, none of another user.
	userScope := sessionmetric.Scope{Kind: sessionmetric.ScopeUser, ID: e.member}
	self := e.as(e.member, rbac.User, entity.NewID[entity.UserKind](e.member).Runtime())
	if got, err := e.authorize(self, sessionmetric.Request{Scope: userScope}); err != nil || got.Partial {
		t.Fatalf("own user scope: %+v, %v", got, err)
	}
	stranger := e.as(e.outsider, rbac.User, entity.NewID[entity.UserKind](e.outsider).Runtime())
	if got, err := e.authorize(stranger, sessionmetric.Request{Scope: userScope}); err != nil || !got.Partial || len(got.Sessions) != 0 {
		t.Fatalf("user scope of another: %+v, %v", got, err)
	}

	// A session shared with the user is read through the user scope of the user.
	shared := e.session(e.owner)
	e.tx(func(tx pgx.Tx) error {
		link := graph.Link{Scope: entity.NewID[entity.UserKind](e.outsider).Runtime(), Entity: shared.Runtime()}
		return graph.New().ResetShare(t.Context(), tx, link, rbac.PermissionRead)
	})
	part, err := e.authorize(stranger, sessionmetric.Request{Scope: e.projectScope()})
	if err != nil || !part.Partial || !slices.Equal(part.Sessions, []entity.SessionID{shared}) {
		t.Fatalf("shared = %+v, %v", part, err)
	}

	// An agent scope runs on the data source of the agent.
	admin := e.as(e.admin, rbac.Superadmin)
	agent := sessionmetric.Scope{Kind: sessionmetric.ScopeAgent, ID: linked}
	if got, err := e.authorize(admin, sessionmetric.Request{Scope: agent}); err != nil || got.DataSource.UUID() != other {
		t.Fatalf("agent = %+v, %v", got, err)
	}
	def := entity.NewID[datasourceentity.Kind](e.source)
	_, err = e.authorize(admin, sessionmetric.Request{Scope: agent, DataSource: &def})
	wantKind(t, err, errcode.InvalidInput)
}

// The pages go through the unfinished sessions, the stopped ones included, and the ended ones in
// one order, with none left out or read twice.
func TestSessionPagesCoverEveryState(t *testing.T) {
	e := newEnv(t)
	paged, err := metricquerystore.New(metricquerystore.Deps{Pipeline: e.env, Sources: e.sources, CandidatePage: 2})
	if err != nil {
		t.Fatal(err)
	}
	e.store = paged
	now := time.Now()
	var want []entity.SessionID
	for i := range 9 {
		id := e.session(e.member)
		created := now.Add(-time.Duration(20-i) * time.Minute)
		switch i % 3 {
		case 0:
			e.scan(`UPDATE sessions SET created_at = $2, state = 'running', desired_state = 'running', terminated_at = NULL WHERE id = $1 RETURNING id`, id.UUID(), created)
		case 1:
			e.scan(`UPDATE sessions SET created_at = $2, state = 'stopped', desired_state = 'stopped', terminated_at = NULL WHERE id = $1 RETURNING id`, id.UUID(), created)
		default:
			e.scan(`UPDATE sessions SET created_at = $2, terminated_at = $3 WHERE id = $1 RETURNING id`, id.UUID(), created, now)
		}
		want = append(want, id)
	}
	member := e.as(e.member, rbac.User, entity.NewID[entity.UserKind](e.member).Runtime())
	for _, scope := range []sessionmetric.Scope{e.projectScope(), {Kind: sessionmetric.ScopeDomain, ID: e.domain}} {
		got, err := e.authorize(member, sessionmetric.Request{Scope: scope})
		if err != nil || len(got.Sessions) != len(want) {
			t.Fatalf("%s: sessions = %d, %v, want %d", scope.Kind, len(got.Sessions), err, len(want))
		}
		for _, id := range want {
			if !slices.Contains(got.Sessions, id) {
				t.Fatalf("%s: %s is missing", scope.Kind, id.UUID())
			}
		}
	}
}

// replicaWithoutASession inserts a deployment of e.member with a replica without a session.
func (e *env) replicaWithoutASession(node uuid.UUID) entity.DeploymentID {
	e.t.Helper()
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	e.provision(id.Runtime(), entity.NewID[entity.ProjectKind](e.project).Runtime())
	e.tx(func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO deployments (id, name, owner_id, domain_id, project_id, resource_group_id, desired_state, state, state_changed_at, replica_count, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'ready', 'ready', now(), 1, now())`, id.UUID(), id.UUID().String(), e.member, e.domain, e.project, e.group); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id, agent_id)
			VALUES (gen_random_uuid(), $1, gen_random_uuid(), gen_random_uuid(), 'running', now(), 'active', gen_random_uuid()::text, $2)`, id.UUID(), node)
		return err
	})
	return id
}

// The project query of a user that reads only sessions or only deployments holds the ids of what
// it reads, and the deployment scope reads the nodes of the replicas without a session.
func TestAuthorizeReplicasWithoutASession(t *testing.T) {
	e := newEnv(t)
	other := e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('other', 'metric', 'prometheus', false) RETURNING id`)
	node := e.agent("linked", &other)
	id := e.replicaWithoutASession(node)
	mine := e.session(e.member)
	window := sessionmetric.Request{Scope: e.projectScope(), From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), MaxSessions: 200, MaxScanned: 100}
	grantRead := func(user uuid.UUID, entityType entity.Type) {
		role := e.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (gen_random_uuid()::text, 'custom', 'ready', 'project', $1) RETURNING id`, e.project)
		e.scan(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true) RETURNING role_id`, role, string(entityType), int16(rbac.PermissionRead))
		e.scan(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2) RETURNING role_id`, user, role)
	}

	// The own sessions only: no deployment.
	member := e.as(e.member, rbac.User, entity.NewID[entity.UserKind](e.member).Runtime())
	got, err := e.authorize(member, window)
	if err != nil || !got.Partial || !slices.Equal(got.Sessions, []entity.SessionID{mine}) ||
		!got.PartialDeployments || len(got.Deployments) != 0 {
		t.Fatalf("sessions only = %+v, %v", got, err)
	}
	// The READ of deployments of the project only: every deployment, no session.
	grantRead(e.outsider, id.Type())
	got, err = e.authorize(e.as(e.outsider, rbac.User), window)
	if err != nil || !got.Partial || len(got.Sessions) != 0 || got.PartialDeployments {
		t.Fatalf("every deployment only = %+v, %v", got, err)
	}

	scope := sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeDeployment, ID: id.UUID()}, From: window.From, To: window.To}
	got, err = e.authorize(e.as(e.outsider, rbac.User), scope)
	if err != nil || got.DataSource.UUID() != other {
		t.Fatalf("deployment scope = %+v, %v", got, err)
	}
	_, err = e.authorize(member, scope)
	wantKind(t, err, errcode.Forbidden)
}

// A user that reads every session and no deployment is limited to the sessions also when the
// scope has no deployment left: the series of a purged one are still stored.
func TestAuthorizeEverySessionAndNoDeployment(t *testing.T) {
	e := newEnv(t)
	e.session(e.member)
	member := e.as(e.member, rbac.User, e.projectScope().Runtime())
	window := sessionmetric.Request{Scope: e.projectScope(), From: time.Now().Add(-time.Hour), To: time.Now(), MaxSessions: 200, MaxScanned: 100}
	got, err := e.authorize(member, window)
	if err != nil || got.Partial || !got.PartialDeployments || len(got.Deployments) != 0 {
		t.Fatalf("got = %+v, %v", got, err)
	}
}

// Deployments the user does not read do not count against the limit of the ids.
func TestAuthorizeMoreUnreadableDeploymentsThanTheLimit(t *testing.T) {
	e := newEnv(t)
	node := e.agent("linked", &e.source)
	e.replicaWithoutASession(node)
	e.replicaWithoutASession(node)
	window := sessionmetric.Request{Scope: e.projectScope(), From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), MaxSessions: 1, MaxScanned: 100}
	got, err := e.authorize(e.as(e.outsider, rbac.User), window)
	if err != nil || !got.PartialDeployments || len(got.Deployments) != 0 {
		t.Fatalf("got = %+v, %v", got, err)
	}
}

// A deployment with a model_deployments row is owned: its scope is decided by the READ of the
// deployment, as that of one nothing owns.
func TestAuthorizeAnOwnedDeployment(t *testing.T) {
	e := newEnv(t)
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	id := uuid.Must(uuid.NewV7())
	e.tx(func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO model_deployments (id) VALUES ($1)`, id)
		return err
	})
	e.provision(entity.NewID[entity.DeploymentKind](id).Runtime(), project)
	req := sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeDeployment, ID: id}}
	reader := e.as(e.owner, rbac.User)
	grant := func(entityType entity.Type) {
		role := e.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (gen_random_uuid()::text, 'custom', 'ready', 'project', $1) RETURNING id`, e.project)
		e.scan(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true) RETURNING role_id`, role, string(entityType), int16(rbac.PermissionRead))
		e.scan(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2) RETURNING role_id`, e.owner, role)
	}

	_, err := e.authorize(reader, req)
	wantKind(t, err, errcode.Forbidden)

	grant(entity.DeploymentKind{}.Type())
	if got, err := e.authorize(reader, req); err != nil || got.DataSource.UUID() != e.source {
		t.Fatalf("got = %+v, %v", got, err)
	}
}

// A refused query reads no data source. A permitted one reads that of the decision, and a secret
// that cannot be read is a value of the answer.
func TestTheDataSourceIsReadWithTheDecision(t *testing.T) {
	e := newEnv(t)
	mine := e.session(e.member)
	source := entity.NewID[datasourceentity.Kind](e.source)
	outsider := e.as(e.outsider, rbac.User)
	for _, scope := range []sessionmetric.Scope{
		{Kind: sessionmetric.ScopeSession, ID: mine.UUID()},
		{Kind: sessionmetric.ScopeDeployment, ID: uuid.Must(uuid.NewV7())},
		{Kind: sessionmetric.ScopeAgent, ID: uuid.Must(uuid.NewV7())},
		{Kind: sessionmetric.ScopeResourceGroup, ID: e.group},
		{Kind: sessionmetric.ScopeGlobal},
	} {
		_, err := e.authorize(outsider, sessionmetric.Request{Scope: scope})
		wantKind(t, err, errcode.Forbidden)
	}
	for _, scope := range []agentmetric.Scope{
		{Kind: agentmetric.ScopeAgent, ID: uuid.Must(uuid.NewV7())},
		{Kind: agentmetric.ScopeResourceGroup, ID: e.group},
		{Kind: agentmetric.ScopeGlobal},
	} {
		_, err := e.store.AuthorizeAgents(outsider, agentmetric.Request{Scope: scope})
		wantKind(t, err, errcode.Forbidden)
	}
	if len(e.sources.reads) != 0 {
		t.Fatalf("refused queries read %v", e.sources.reads)
	}

	admin := e.as(e.admin, rbac.Superadmin)
	req := sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeGlobal}}
	got, err := e.store.AuthorizeSessions(admin, req)
	if err != nil || got.Source.Err != nil || got.Source.Connection.ID != source || !slices.Equal(e.sources.reads, []datasourceentity.DataSourceID{source}) {
		t.Fatalf("got = %v, %v, reads = %v", got.Source, err, e.sources.reads)
	}
	e.sources.secretErr = &datasource.SecretError{Name: "default", Err: errors.New("no key")}
	got, err = e.store.AuthorizeSessions(admin, req)
	if err != nil {
		t.Fatal(err)
	}
	wantKind(t, got.Source.Err, errcode.Unavailable)
}
