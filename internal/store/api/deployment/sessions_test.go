package deploymentstore_test

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// roleGrant is a role of a scope that holds the permission on every entity of the type.
type roleGrant struct {
	ScopeType entity.Type
	ScopeID   uuid.UUID
	On        entity.Type
	Perm      rbac.Permission
}

// userWithRole returns the context of the user, who is not the superadmin, with the roles.
func (e *env) userWithRole(t *testing.T, userID uuid.UUID, grants ...roleGrant) context.Context {
	t.Helper()
	for _, g := range grants {
		// A row of permissions holds one bit.
		var bits []seed.Grant
		for _, bit := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate, rbac.PermissionSoftDelete, rbac.PermissionHardDelete} {
			if g.Perm.Covers(bit) {
				bits = append(bits, seed.Grant{On: g.On, Perm: bit})
			}
		}
		seed.NewRole(t, e.pool, seed.Role{
			Scope:  entity.RuntimeID{Type: g.ScopeType, UUID: g.ScopeID},
			Grants: bits,
			Users:  []entity.UserID{entity.NewID[entity.UserKind](userID)},
		})
	}
	c := requestctx.WithRequestID(context.Background(), "request-3")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](userID), Role: rbac.User}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}

// provisionIn gives an entity its node in the permission graph under the scopes, as the create
// of the entity does.
func (e *env) provisionIn(t *testing.T, id entity.RuntimeID, scopes ...entity.RuntimeID) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id, scopes)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// addProject makes another project of the domain.
func (e *env) addProject(t *testing.T) uuid.UUID {
	t.Helper()
	return seed.NewProject(t, e.pool, seed.Project{Domain: entity.NewID[entity.DomainKind](e.domain)}).UUID()
}

// sessionSeed is a session to insert; user is nil for a session of no user.
type sessionSeed struct {
	dep     entity.DeploymentID
	project uuid.UUID
	user    *uuid.UUID
}

// sessionOfUser inserts a session of a new replica of the deployment, in the project, and gives
// it its node in the permission graph under the scopes.
func (e *env) sessionOfUser(t *testing.T, g sessionSeed, scopes ...entity.RuntimeID) entity.SessionID {
	t.Helper()
	dep, project, user := g.dep, g.project, g.user
	var number int
	if err := e.pool.QueryRow(t.Context(), `SELECT COALESCE(max(revision_number), 0) + 1 FROM deployment_revisions WHERE deployment_id = $1`, dep.UUID()).Scan(&number); err != nil {
		t.Fatal(err)
	}
	revision := e.revision(t, dep, number)
	group := e.replicaGroup(t, dep, revision)
	replica := e.scan(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic) VALUES ($1, $2, $3, 'running', now(), 'active') RETURNING id`, dep.UUID(), group, revision)
	id := e.scan(t, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, replica_id, user_id)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, 'running', 'strict', '{}', 'running', now(), now(), $3, $4) RETURNING id`, e.group, project, replica, user)
	sid := entity.NewID[entity.SessionKind](id)
	e.provisionIn(t, sid.Runtime(), scopes...)
	return sid
}

// A user whose only roles are of its own user scope reads the sessions of its deployment: the
// owner user scope is a scope of the deployment and of the sessions, and no role of the
// project holds the READ of a session.
func TestListSessionsReadsThroughTheOwnerUserScope(t *testing.T) {
	e := newEnv(t)
	owner := e.newUser(t)
	project, user := entity.NewID[entity.ProjectKind](e.project).Runtime(), entity.NewID[entity.UserKind](owner).Runtime()
	id := e.insert(t, fixture{name: "mine", owner: &owner})
	e.provisionIn(t, id.Runtime(), project, user)
	one := e.sessionOfUser(t, sessionSeed{dep: id, project: e.project, user: &owner}, project, user)
	two := e.sessionOfUser(t, sessionSeed{dep: id, project: e.project, user: &owner}, project, user)
	userType := entity.UserKind{}.Type()
	ctx := e.userWithRole(t, owner,
		roleGrant{ScopeType: userType, ScopeID: owner, On: deployment.Type(), Perm: rbac.PermissionRead},
		roleGrant{ScopeType: userType, ScopeID: owner, On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead})

	got, err := e.store.ListSessions(ctx, id, session.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]entity.SessionID, len(got.Items))
	for i, s := range got.Items {
		ids[i] = s.ID
	}
	if got.Total != 2 || !slices.Contains(ids, one) || !slices.Contains(ids, two) {
		t.Fatalf("sessions = %+v, want the two sessions of the deployment", got)
	}
}

// Of the sessions of two projects under one deployment, a user that may read the sessions of
// one project sees those only, and the total counts them. Without the READ of the deployment
// the list is forbidden.
func TestListSessionsLeavesOutTheSessionsTheUserMayNotRead(t *testing.T) {
	e := newEnv(t)
	other := e.addProject(t)
	project, otherProject := entity.NewID[entity.ProjectKind](e.project).Runtime(), entity.NewID[entity.ProjectKind](other).Runtime()
	id := e.insert(t, fixture{name: "shared"})
	e.provisionIn(t, id.Runtime(), project)
	mine := e.sessionOfUser(t, sessionSeed{dep: id, project: e.project}, project)
	e.sessionOfUser(t, sessionSeed{dep: id, project: other}, otherProject)
	// A second deployment of the same project, with a session the reader may read, is not listed.
	second := e.insert(t, fixture{name: "other"})
	e.provisionIn(t, second.Runtime(), project)
	e.sessionOfUser(t, sessionSeed{dep: second, project: e.project}, project)
	reader := e.newUser(t)
	e.provision(t, entity.NewID[entity.UserKind](reader).Runtime())
	projectType := entity.ProjectKind{}.Type()
	ctx := e.userWithRole(t, reader,
		roleGrant{ScopeType: projectType, ScopeID: e.project, On: deployment.Type(), Perm: rbac.PermissionRead},
		roleGrant{ScopeType: projectType, ScopeID: e.project, On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead})

	got, err := e.store.ListSessions(ctx, id, session.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || len(got.Items) != 1 || got.Items[0].ID != mine {
		t.Fatalf("sessions = %+v, want only the session of the project the user reads", got)
	}
	all, err := e.store.ListSessions(e.admin, id, session.SearchInput{})
	if err != nil || all.Total != 2 {
		t.Fatalf("superadmin = %+v, %v, want both sessions", all, err)
	}

	stranger := e.newUser(t)
	e.provision(t, entity.NewID[entity.UserKind](stranger).Runtime())
	noDeployment := e.userWithRole(t, stranger, roleGrant{ScopeType: projectType, ScopeID: other, On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead})
	_, err = e.store.ListSessions(noDeployment, id, session.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

// The list holds the sessions of the deployment that Gate.Bulk allows the user, over every page.
func TestDeploymentSessionsAreThoseTheBulkDecisionAllows(t *testing.T) {
	e := newEnv(t)
	listed := e.insert(t, fixture{name: "listed"})
	other := e.insert(t, fixture{name: "other"})
	e.provisionIn(t, listed.Runtime())
	e.provisionIn(t, other.Runtime())
	newSession := func(dep entity.DeploymentID, project entity.ProjectID) entity.SessionID {
		return e.sessionOfUser(t, sessionSeed{dep: dep, project: project.UUID()}, project.Runtime())
	}
	sessionstoretest.ListContrast{
		Op:      deployment.ListSessionsOperation(),
		Parents: []entity.RuntimeID{listed.Runtime()},
		NewSession: func(_ int, project entity.ProjectID) entity.SessionID {
			return newSession(listed, project)
		},
		NewOtherSession: func(project entity.ProjectID) { newSession(other, project) },
		List: func(pool *pgxpool.Pool) sessionstoretest.PageList {
			store := newStoreOn(t, pool)
			return func(ctx context.Context, page query.Page) ([]sessionstoretest.ListedPage, error) {
				res, err := store.ListSessions(ctx, listed, session.SearchInput{Page: page})
				return []sessionstoretest.ListedPage{listedPage(res)}, err
			}
		},
	}.Run(sessionstoretest.NewFixture(t, e.pool))
}

func listedPage(res query.Result[session.Session]) sessionstoretest.ListedPage {
	out := sessionstoretest.ListedPage{Total: res.Total}
	for _, s := range res.Items {
		out.IDs = append(out.IDs, s.ID)
	}
	return out
}

// sentSQL keeps the statements a pool sends. The test reads on one goroutine.
type sentSQL struct{ sent []string }

func (s *sentSQL) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.sent = append(s.sent, d.SQL)
	return ctx
}

func (*sentSQL) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A page of the sessions reads no id list of the replicas or the sessions of the deployment:
// the replicas are a condition of the statement that reads the sessions. A deployment with no
// replica has no session.
func TestListSessionsReadsNoIDListOfTheDeployment(t *testing.T) {
	e := newEnv(t)
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	id, empty := e.insert(t, fixture{name: "listed"}), e.insert(t, fixture{name: "no-replica"})
	e.provisionIn(t, id.Runtime(), project)
	e.provisionIn(t, empty.Runtime(), project)
	e.sessionOfUser(t, sessionSeed{dep: id, project: e.project}, project)
	e.sessionOfUser(t, sessionSeed{dep: id, project: e.project}, project)
	tracer := &sentSQL{}
	cfg := e.pool.Config().Copy()
	dbtest.Trace(cfg, tracer)
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	store := newStoreOn(t, traced)

	res, err := store.ListSessions(e.admin, empty, session.SearchInput{})
	if err != nil || res.Total != 0 || len(res.Items) != 0 {
		t.Fatalf("a deployment with no replica = %+v, %v", res, err)
	}
	tracer.sent = nil
	limit := 1
	res, err = store.ListSessions(e.admin, id, session.SearchInput{Page: query.Page{Limit: &limit}})
	if err != nil || res.Total != 2 || len(res.Items) != 1 {
		t.Fatalf("one page = %+v, %v", res, err)
	}
	conditioned := 0
	for _, sql := range tracer.sent {
		if !strings.Contains(sql, "replicas") {
			continue
		}
		if !strings.Contains(sql, `"sessions"`) {
			t.Errorf("the replicas are read apart from the sessions: %s", sql)
		}
		conditioned++
	}
	if conditioned == 0 {
		t.Error("no statement bounds the sessions by the replicas")
	}
}

// The page of the sessions of a deployment is found through the indexes of replicas and of
// sessions.replica_id, not by a read of every session.
func TestDeploymentSessionsIndex(t *testing.T) {
	e := newEnv(t)
	spec, _ := deploymentstore.SessionSpecOf(e.store)
	stmt, err := spec.Statement(search.Query{
		Where: search.And(
			deploymentstore.DeploymentSessionsCond(entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))),
			search.ReadableSession(schema.SessionsID, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))),
		),
		Columns: []schema.AnyCol{spec.IDColumn()},
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&plan); err != nil {
		t.Fatalf("explain: %v\n%s", err, stmt.SQL)
	}
	t.Log(plan)
	for _, index := range []string{"ix_replicas_deployment_id", "uq_sessions_replica_id"} {
		if !strings.Contains(plan, index) {
			t.Errorf("%s is not used:\n%s\n%s", index, stmt.SQL, plan)
		}
	}
	if strings.Contains(plan, `"Seq Scan"`) {
		t.Errorf("the conditions scan a table:\n%s\n%s", stmt.SQL, plan)
	}
}

func TestListSessionsOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := deploymentstore.SessionSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
