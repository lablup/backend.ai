package deploymentstore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// noAudit records nothing: the audit entry is not what these tests check.
type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// counter counts the notifications of the reconciler.
type counter struct{ n atomic.Int32 }

func (c *counter) Notify(entity.Type) { c.n.Add(1) }

type env struct {
	store *deploymentstore.Store
	pool  *pgxpool.Pool
	wake  *counter
	admin context.Context

	// The rows the deployments of the tests belong to.
	domain  uuid.UUID
	user    uuid.UUID
	project uuid.UUID
	group   uuid.UUID
	variant uuid.UUID
}

// world is the rows of the env the components of its deployments refer to.
func (e *env) world() *deploymentstoretest.World {
	return &deploymentstoretest.World{Pool: e.pool, Project: e.project, Group: e.group, Variant: e.variant}
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func (e *env) scan(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// newUser makes a user of the domain.
func (e *env) newUser(t *testing.T) uuid.UUID {
	t.Helper()
	return seed.NewUser(t, e.pool, seed.User{Domain: entity.NewID[entity.DomainKind](e.domain)}).UUID()
}

// provision gives an entity its node in the permission graph.
func (e *env) provision(t *testing.T, id entity.RuntimeID) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	wake := &counter{}
	store := buildStore(t, pool, wake)
	e := &env{store: store, pool: pool, wake: wake}
	domain := seed.NewDomain(t, pool, seed.Domain{})
	e.domain = domain.UUID()
	e.user = e.newUser(t)
	e.project = seed.NewProject(t, pool, seed.Project{Domain: domain}).UUID()
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, pool, e.domain, e.project)
	seed.NewCudaMemSlot(t, pool)
	profile := e.scan(t, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+suffix())
	e.group = e.scan(t, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+suffix(), profile)
	e.variant = e.scan(t, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ($1, '{}') RETURNING id`, "rv"+suffix())
	r := requestctx.WithRequestID(context.Background(), "request-1")
	r = requestctx.WithClientIP(r, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](e.user), Role: rbac.Superadmin}
	e.admin = requestctx.WithActor(r, requestctx.UserActor(u, u))
	return e
}

// newStoreOn is a store over the pool, for a test that does not read the wakeups.
func newStoreOn(t *testing.T, pool *pgxpool.Pool) *deploymentstore.Store {
	t.Helper()
	return buildStore(t, pool, &counter{})
}

func buildStore(t *testing.T, pool *pgxpool.Pool, wake *counter) *deploymentstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noAudit{}, Positions: writepos.New()},
		History:  history.New(),
		Wakeup:   wake,
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// fixture is the columns of a deployment a test sets; the rest take the defaults.
type fixture struct {
	name         string
	desired      string
	replicaCount int
	desiredCount *int
	creator      *uuid.UUID
	owner        *uuid.UUID
	terminatedAt *time.Time
}

func (e *env) insert(t *testing.T, f fixture) entity.DeploymentID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if f.desired == "" {
		f.desired = "ready"
	}
	state := "ready"
	if f.terminatedAt != nil {
		state = "terminated"
	}
	owner := e.user
	if f.owner != nil {
		owner = *f.owner
	}
	e.exec(t, `INSERT INTO deployments
		(id, name, domain_id, project_id, resource_group_id, creator_id, owner_id, desired_state, state, state_changed_at,
		 replica_count, desired_replica_count, terminated_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $12, now(), $9, $10, $11, now())`,
		id, f.name, e.domain, e.project, e.group, f.creator, owner, f.desired, f.replicaCount, f.desiredCount, f.terminatedAt, state)
	return entity.NewID[entity.DeploymentKind](id)
}

// revision adds a revision of a deployment that names no model.
func (e *env) revision(t *testing.T, deploymentID entity.DeploymentID, number int) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO deployment_revisions (deployment_id, revision_number, termination_grace_period)
		VALUES ($1, $2, 0) RETURNING id`, deploymentID.UUID(), number)
}

// replicaGroup adds a replica group of a deployment with a current revision and a session
// group of its own: the session group of a replica group is unique.
func (e *env) replicaGroup(t *testing.T, deploymentID entity.DeploymentID, current uuid.UUID) uuid.UUID {
	t.Helper()
	sessionGroup := e.scan(t, `INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement) VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, e.project, e.user)
	return e.scan(t, `INSERT INTO replica_groups
		(deployment_id, current_revision_id, session_group_id, state, state_changed_at)
		VALUES ($1, $2, $3, 'ready', now()) RETURNING id`, deploymentID.UUID(), current, sessionGroup)
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Kind != kind {
		t.Fatalf("err = %v, want kind %s", err, kind)
	}
}

func TestGetReadsTheCurrentRevisionOfThePrimaryReplicaGroup(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	revision := e.revision(t, id, 1)
	group := e.replicaGroup(t, id, revision)
	if _, err := e.pool.Exec(t.Context(), `UPDATE deployments SET primary_replica_group_id = $2 WHERE id = $1`, id.UUID(), group); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentRevisionID == nil || *got.CurrentRevisionID != revision {
		t.Fatalf("current revision = %v, want %s", got.CurrentRevisionID, revision)
	}
	res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Page: query.Page{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].CurrentRevisionID == nil || *res.Items[0].CurrentRevisionID != revision {
		t.Fatalf("search = %+v, want the current revision", res.Items)
	}
}

func TestGetOfADeploymentWithNullColumns(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.CreatorID != nil || got.URL != nil || got.TerminatedAt != nil || got.CurrentRevisionID != nil || got.DesiredReplicaCount != nil {
		t.Fatalf("nullable columns = %+v, want nil", got)
	}
}

func TestUpdateOfADeploymentWhoseTerminationIsRequestedIsAConflict(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web", desired: "terminated"})
	_, err := e.store.Update(e.admin, id, deployment.UpdateInput{Name: patch.Set("api")})
	wantKind(t, err, errcode.Conflict)
	got, err := e.store.Get(e.admin, id)
	if err != nil || got.Name != "web" {
		t.Fatalf("name = %q, err = %v, want web", got.Name, err)
	}
}

func TestUpdateOfReplicaCountClearsTheDesiredCount(t *testing.T) {
	e := newEnv(t)
	desired := 5
	id := e.insert(t, fixture{name: "web", replicaCount: 2, desiredCount: &desired})
	got, err := e.store.Update(e.admin, id, deployment.UpdateInput{Name: patch.Set("api")})
	if err != nil || got.DesiredReplicaCount == nil {
		t.Fatalf("a name change keeps the desired count: %v %v", got.DesiredReplicaCount, err)
	}
	got, err = e.store.Update(e.admin, id, deployment.UpdateInput{ReplicaCount: patch.Set(int32(3))})
	if err != nil {
		t.Fatal(err)
	}
	if got.ReplicaCount != 3 || got.DesiredReplicaCount != nil {
		t.Fatalf("replica count = %d, desired = %v, want 3 and nil", got.ReplicaCount, got.DesiredReplicaCount)
	}
}

func TestSearchWithNegativeFiltersMatchesTheNullRows(t *testing.T) {
	e := newEnv(t)
	creator := e.newUser(t)
	url, ended := "https://a.example", time.Now().Add(-time.Hour)
	e.insert(t, fixture{name: "none"})
	e.insert(t, fixture{name: "set", creator: &creator, terminatedAt: &ended})
	names := func(f deployment.Filter) []string {
		res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range res.Items {
			out = append(out, d.Name)
		}
		return out
	}
	other := "https://b.example"
	if got := names(deployment.Filter{URL: &query.StringFilter{NotEquals: &other}}); len(got) != 2 {
		t.Fatalf("url not_equals = %v, want both", got)
	}
	if got := names(deployment.Filter{CreatorID: &query.UUIDFilter{NotEquals: &creator}}); len(got) != 1 || got[0] != "none" {
		t.Fatalf("creator not_equals = %v, want none", got)
	}
	if got := names(deployment.Filter{TerminatedAt: &query.TimeFilter{NotEquals: &ended}}); len(got) != 1 || got[0] != "none" {
		t.Fatalf("terminated_at not_equals = %v, want none", got)
	}
	count := int64(3)
	e.insert(t, fixture{name: "counted", desiredCount: new(3)})
	if got := names(deployment.Filter{DesiredReplicaCount: &query.IntFilter{Equals: &count}}); len(got) != 1 || got[0] != "counted" {
		t.Fatalf("desired_replica_count equals = %v, want counted", got)
	}
	if got := names(deployment.Filter{DesiredReplicaCount: &query.IntFilter{NotEquals: &count}}); len(got) != 2 || slices.Contains(got, "counted") {
		t.Fatalf("desired_replica_count not_equals = %v, want the two without a count", got)
	}
	// A top-level NOT negates the whole condition as SQL does: the NULL rows are not in it.
	if got := names(deployment.Filter{Not: []deployment.Filter{{CreatorID: &query.UUIDFilter{Equals: &creator}}}}); len(got) != 0 {
		t.Fatalf("not creator equals = %v, want none: NOT of a NULL is not true", got)
	}
	// The url is the address of an ingress frontend: a deployment with no frontend does not have
	// the url, and the NOT matches it.
	if got := names(deployment.Filter{Not: []deployment.Filter{{URL: &query.StringFilter{Equals: &url}}}}); len(got) != 3 {
		t.Fatalf("not url equals = %v, want the three with no ingress frontend", got)
	}
}

func TestTerminate(t *testing.T) {
	t.Run("requests the termination, records it and wakes the reconciler", func(t *testing.T) {
		e := newEnv(t)
		id := e.insert(t, fixture{name: "web"})
		got, err := e.store.Terminate(e.admin, id, deployment.TerminateInput{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if got.DesiredState != deployment.DesiredTerminated {
			t.Fatalf("desired_state = %s, want terminated", got.DesiredState)
		}
		var forced bool
		var records int
		if err := e.pool.QueryRow(t.Context(), `SELECT force_requested_at IS NOT NULL FROM deployments WHERE id = $1`, id.UUID()).Scan(&forced); err != nil || !forced {
			t.Fatalf("force_requested_at set = %v, err = %v", forced, err)
		}
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_id = $1 AND to_state = 'terminated'`, id.UUID()).Scan(&records); err != nil || records != 1 {
			t.Fatalf("history rows = %d, err = %v, want 1", records, err)
		}
		if e.wake.n.Load() != 1 {
			t.Fatalf("notifications = %d, want 1", e.wake.n.Load())
		}
	})
	t.Run("a repeated request changes nothing and succeeds", func(t *testing.T) {
		e := newEnv(t)
		id := e.insert(t, fixture{name: "web", desired: "terminated"})
		if _, err := e.store.Terminate(e.admin, id, deployment.TerminateInput{}); err != nil {
			t.Fatal(err)
		}
		var records int
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_id = $1`, id.UUID()).Scan(&records); err != nil || records != 0 {
			t.Fatalf("history rows = %d, err = %v, want 0", records, err)
		}
		if e.wake.n.Load() != 0 {
			t.Fatalf("notifications = %d, want 0", e.wake.n.Load())
		}
	})
	t.Run("a deployment that does not exist is not found", func(t *testing.T) {
		e := newEnv(t)
		_, err := e.store.Terminate(e.admin, entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())), deployment.TerminateInput{})
		wantKind(t, err, errcode.NotFound)
	})
	t.Run("a partial bulk request fails the missing item only and wakes once", func(t *testing.T) {
		e := newEnv(t)
		a, b := e.insert(t, fixture{name: "a"}), e.insert(t, fixture{name: "b"})
		missing := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
		res, err := e.store.PartialBulkTerminate(e.admin, deployment.BulkTerminateInput{IDs: []entity.DeploymentID{a, b, missing}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Successes) != 2 || len(res.Failed) != 1 {
			t.Fatalf("result = %+v, want two successes and one failure", res)
		}
		if e.wake.n.Load() != 1 {
			t.Fatalf("notifications = %d, want 1", e.wake.n.Load())
		}
	})
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := deploymentstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
