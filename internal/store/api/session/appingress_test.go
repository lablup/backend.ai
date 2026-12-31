package sessionstore_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/deployment/deploymentstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// defaultRow is the row ingressRows reads for the ingress a start makes in the default group.
const defaultRow = "jupyter default-authenticated - 443 pending"

// allowDefaultGroup lets the domain and the project of the world use the default groups, which
// the start of an app with no saved group needs.
func (e *env) allowDefaultGroup(t *testing.T) {
	t.Helper()
	deploymentstoretest.AllowDefaultIngressGatewayGroups(t, e.Pool, e.Domain, e.Project)
}

// running creates a session of createWithFrontends and sets it running.
func (e *env) running(t *testing.T, name string, items []session.AppFrontendInput) entity.SessionID {
	t.Helper()
	e.provision(t)
	e.allowDefaultGroup(t)
	out, err := e.createWithFrontends(t, name, items)
	if err != nil {
		t.Fatal(err)
	}
	e.set(t, out.ID.UUID(), `UPDATE sessions SET state = 'running', terminated_at = NULL WHERE id = $1`)
	return out.ID
}

func (e *env) startApp(ctx context.Context, id entity.SessionID, name string) (session.AppRequest, error) {
	return e.store.StartApp(ctx, id, session.StartAppInput{Name: name})
}

func (e *env) ingressCount(t *testing.T, id entity.SessionID) int {
	t.Helper()
	return e.number(t, `SELECT count(*) FROM ingresses WHERE entity_id = $1`, id.UUID())
}

// appUser returns a user with the permissions on the types in the project of the world.
func (e *env) appUser(t *testing.T, grants map[entity.Type]rbac.Permission) context.Context {
	t.Helper()
	user := entity.NewID[entity.UserKind](e.NewUser(t))
	project := entity.NewID[entity.ProjectKind](e.Project).Runtime()
	f := sessionstoretest.NewFixture(t, e.Pool)
	for typ, perm := range grants {
		f.Grant(user, project, typ, perm)
	}
	ctx, _ := userCtx(rbac.User, user.UUID())
	return ctx
}

// waitForLocks waits until n statements of the database wait for a lock.
func (e *env) waitForLocks(t *testing.T, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		return e.number(t, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) >= n
	}, 10*time.Second, 10*time.Millisecond)
}

// holdSession locks the row of the session in a transaction of its own.
func (e *env) holdSession(t *testing.T, id entity.SessionID) pgx.Tx {
	t.Helper()
	holder, err := e.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.WithoutCancel(t.Context())) })
	if _, err := holder.Exec(t.Context(), `SELECT 1 FROM sessions WHERE id = $1 FOR UPDATE`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	return holder
}

func ingressOfRequest(t *testing.T, r session.AppRequest) ingress.IngressID {
	t.Helper()
	if r.IngressID == nil {
		t.Fatal("the request has no ingress")
	}
	return *r.IngressID
}

// The first start of an app makes its ingress and address, and the later requests and reads
// take that one.
func TestAStartMakesTheIngressOfTheApp(t *testing.T) {
	e := newEnv(t)
	id := e.running(t, "apps", nil)
	recorded := &keepAudit{}
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.Pool, nil, nil, ""), Gate: sessionstoretest.NewFixture(t, e.Pool).Gate(), Audit: recorded, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   e.wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	woken := e.wake.count()
	start, err := store.StartApp(e.admin, id, session.StartAppInput{Name: "jupyter"})
	if err != nil {
		t.Fatal(err)
	}
	made := ingressOfRequest(t, start)
	if got := e.ingressRows(t, id); !slices.Equal(got, []string{defaultRow}) {
		t.Errorf("ingresses = %v", got)
	}
	if got := e.wake.count() - woken; got != 1 {
		t.Errorf("wake-ups of the addresses = %d, want 1", got)
	}
	if len(recorded.entries) != 1 || !slices.Contains(recorded.entries[0].Targets, made.Runtime()) {
		t.Errorf("audit entries = %+v, want one that names the ingress", recorded.entries)
	}
	again, err := e.startApp(e.admin, id, "jupyter")
	if err != nil {
		t.Fatal(err)
	}
	stop, err := e.store.StopApp(e.admin, id, "jupyter")
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.GetAppRequest(e.admin, start.ID)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := e.store.ListAppRequests(e.admin, id, session.AppRequestSearchInput{Page: firstPage()})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range append(listed.Items, again, stop, got) {
		if ingressOfRequest(t, r) != made {
			t.Errorf("ingress of %s = %s, want %s", r.ID, r.IngressID, made)
		}
	}
	if got := e.ingressRows(t, id); !slices.Equal(got, []string{defaultRow}) {
		t.Errorf("ingresses after more requests = %v", got)
	}
	if got := e.wake.count() - woken; got != 1 {
		t.Errorf("wake-ups of the addresses after more requests = %d, want 1", got)
	}
}

func TestAStartMakesTheIngressInTheSavedGroup(t *testing.T) {
	e := newEnv(t)
	inner := e.ingressGroup(t, "inner", true)
	id := e.running(t, "saved", []session.AppFrontendInput{{AppName: "jupyter", GroupID: inner}})
	if _, err := e.startApp(e.admin, id, "jupyter"); err != nil {
		t.Fatal(err)
	}
	if got, want := e.ingressRows(t, id), []string{"jupyter inner - 443 pending"}; !slices.Equal(got, want) {
		t.Errorf("ingresses = %v, want %v", got, want)
	}
}

// makeReplica makes the session a replica of a new deployment.
func (e *env) makeReplica(t *testing.T, id entity.SessionID) {
	t.Helper()
	deployment := uuid.Must(uuid.NewV7())
	args := pgx.NamedArgs{"id": deployment, "project": e.Project, "owner": e.User, "group": e.Group, "session": id.UUID()}
	e.Exec(t, `INSERT INTO deployments (id, name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		SELECT @id, 'replicas', p.domain_id, p.id, @group, @owner, 'ready', 'ready', now(), 1, now() FROM projects p WHERE p.id = @project`, args)
	e.Exec(t, `INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES (@id, 1)`, args)
	e.Exec(t, `WITH sg AS (INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
			VALUES (@project, @owner, 'spread', 'preferred') RETURNING id),
		rg AS (INSERT INTO replica_groups (deployment_id, current_revision_id, session_group_id, state, state_changed_at)
			SELECT r.deployment_id, r.id, sg.id, 'ready', now() FROM deployment_revisions r, sg WHERE r.deployment_id = @id
			RETURNING id, deployment_id, current_revision_id),
		replica AS (INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
			SELECT deployment_id, id, current_revision_id, 'running', now(), 'active' FROM rg RETURNING id)
		UPDATE sessions s SET replica_id = replica.id FROM replica WHERE s.id = @session`, args)
}

// A session created with an empty list, a replica session, a TCP app and a name too long for an
// ingress take the request with no ingress.
func TestAStartMakesNoIngress(t *testing.T) {
	long := strings.Repeat("a", 65)
	for _, c := range []struct {
		name, app string
		items     []session.AppFrontendInput
		arrange   func(t *testing.T, e *env, id entity.SessionID)
	}{
		{name: "empty list", app: "jupyter", items: []session.AppFrontendInput{}},
		{name: "TCP app", app: "sshd"},
		{name: "replica", app: "jupyter", arrange: func(t *testing.T, e *env, id entity.SessionID) { e.makeReplica(t, id) }},
		{name: "long name", app: long, arrange: func(t *testing.T, e *env, id entity.SessionID) {
			e.Exec(t, `INSERT INTO session_apps (session_id, name, protocol, port) VALUES (@id, @name, 'http', 9000)`,
				pgx.NamedArgs{"id": id.UUID(), "name": long})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			id := e.running(t, "none", c.items)
			if c.arrange != nil {
				c.arrange(t, e, id)
			}
			woken := e.wake.count()
			got, err := e.startApp(e.admin, id, c.app)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != session.AppRequestPending || got.IngressID != nil {
				t.Errorf("request = %s of ingress %s, want pending with none", got.Status, got.IngressID)
			}
			if n := e.ingressCount(t, id); n != 0 || e.wake.count() != woken {
				t.Errorf("ingresses = %d and wake-ups = %d, want none", n, e.wake.count()-woken)
			}
		})
	}
}

// An ingress being deleted takes no other one beside it: the start is recorded alone.
func TestAStartWithAnIngressBeingDeletedMakesNone(t *testing.T) {
	e := newEnv(t)
	id := e.running(t, "purging", nil)
	first, err := e.startApp(e.admin, id, "jupyter")
	if err != nil {
		t.Fatal(err)
	}
	e.set(t, id.UUID(), `UPDATE ingresses SET desired_state = 'purged' WHERE entity_id = $1`)
	got, err := e.startApp(e.admin, id, "jupyter")
	if err != nil {
		t.Fatal(err)
	}
	if ingressOfRequest(t, got) != ingressOfRequest(t, first) || e.ingressCount(t, id) != 1 {
		t.Errorf("ingress = %s of %d, want the one being deleted", got.IngressID, e.ingressCount(t, id))
	}
}

// A start that makes an ingress needs the CREATE of an ingress in the project; one of an app
// that has an ingress needs the UPDATE of the session alone.
func TestAStartNeedsTheIngressCreateToMakeAnIngress(t *testing.T) {
	e := newEnv(t)
	id := e.running(t, "permission", nil)
	update := e.appUser(t, map[entity.Type]rbac.Permission{session.Type(): rbac.PermissionUpdate})
	woken := e.wake.count()
	_, err := e.startApp(update, id, "jupyter")
	wantKind(t, err, errcode.Forbidden)
	if got := e.requestStatuses(t); len(got) != 0 || e.ingressCount(t, id) != 0 || e.wake.count() != woken {
		t.Errorf("a refused start left requests %v and %d ingresses", got, e.ingressCount(t, id))
	}
	create := e.appUser(t, map[entity.Type]rbac.Permission{session.Type(): rbac.PermissionUpdate, ingress.Kind{}.Type(): rbac.PermissionCreate})
	if _, err := e.startApp(create, id, "jupyter"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.startApp(update, id, "jupyter"); err != nil {
		t.Fatalf("a start of an app with an ingress = %v", err)
	}
	if got, want := e.requestStatuses(t), []string{"start:superseded", "start:pending"}; !slices.Equal(got, want) || e.ingressCount(t, id) != 1 {
		t.Errorf("requests = %v with %d ingresses, want %v with 1", got, e.ingressCount(t, id), want)
	}
}

// A start whose ingress is refused records no request and leaves the pending one.
func TestARefusedStartLeavesNoRequestAndNoIngress(t *testing.T) {
	for _, c := range []struct {
		name  string
		items func(t *testing.T, e *env) []session.AppFrontendInput
		spoil string
	}{
		{name: "saved group not allowed", items: func(t *testing.T, e *env) []session.AppFrontendInput {
			return []session.AppFrontendInput{{AppName: "jupyter", GroupID: e.ingressGroup(t, "gone", true)}}
		}, spoil: `DELETE FROM entity_ingress_gateway_group_relations
			WHERE ingress_gateway_group_id IN (SELECT id FROM ingress_gateway_groups WHERE name = 'gone')`},
		{name: "default group not allowed", spoil: `DELETE FROM entity_ingress_gateway_group_relations`},
		{name: "no default group", spoil: `UPDATE ingress_gateway_groups SET is_default = false`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			var items []session.AppFrontendInput
			if c.items != nil {
				items = c.items(t, e)
			}
			id := e.running(t, "refused", items)
			if _, err := e.store.StopApp(e.admin, id, "jupyter"); err != nil {
				t.Fatal(err)
			}
			e.Exec(t, c.spoil)
			woken, requests := e.wake.count(), e.wake.appCount()
			_, err := e.startApp(e.admin, id, "jupyter")
			wantKind(t, err, errcode.InvalidInput)
			wantPath(t, err, "name")
			if got, want := e.requestStatuses(t), []string{"stop:pending"}; !slices.Equal(got, want) {
				t.Errorf("requests = %v, want %v", got, want)
			}
			if n := e.ingressCount(t, id); n != 0 || e.wake.count() != woken || e.wake.appCount() != requests {
				t.Errorf("ingresses = %d, want none and no wake-up", n)
			}
		})
	}
}

// A start that read an ingress before the write asked no CREATE. When the app has none under the
// lock of the session it makes none and is a conflict.
func TestAStartDoesNotMakeAnIngressWithoutTheCreateItDidNotAsk(t *testing.T) {
	e := newEnv(t)
	id := e.running(t, "race", nil)
	if _, err := e.startApp(e.admin, id, "jupyter"); err != nil {
		t.Fatal(err)
	}
	update := e.appUser(t, map[entity.Type]rbac.Permission{session.Type(): rbac.PermissionUpdate})
	holder := e.holdSession(t, id)
	// The ingress stops being that of the app.
	if _, err := holder.Exec(t.Context(), `UPDATE ingress_backends SET app_name = 'other' WHERE entity_id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.startApp(update, id, "jupyter")
		done <- err
	}()
	e.waitForLocks(t, 1)
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantKind(t, <-done, errcode.Conflict)
	if got, want := e.requestStatuses(t), []string{"start:pending"}; !slices.Equal(got, want) || e.ingressCount(t, id) != 1 {
		t.Errorf("requests = %v with %d ingresses, want %v with 1", got, e.ingressCount(t, id), want)
	}
}

// Two starts of one app at the same time make one ingress with one address.
func TestStartsOfAnAppAtOnceMakeOneIngress(t *testing.T) {
	e := newEnv(t)
	id := e.running(t, "at-once", nil)
	holder := e.holdSession(t, id)
	type result struct {
		request session.AppRequest
		err     error
	}
	done := make(chan result, 2)
	for range 2 {
		go func() {
			r, err := e.startApp(e.admin, id, "jupyter")
			done <- result{request: r, err: err}
		}()
	}
	e.waitForLocks(t, 2)
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got []ingress.IngressID
	for range 2 {
		r := <-done
		if r.err != nil {
			t.Fatal(r.err)
		}
		got = append(got, ingressOfRequest(t, r.request))
	}
	if got[0] != got[1] {
		t.Errorf("ingresses of the requests = %v, want one", got)
	}
	if rows := e.ingressRows(t, id); !slices.Equal(rows, []string{defaultRow}) {
		t.Errorf("ingresses = %v", rows)
	}
}

// A session that takes no request is a conflict for a caller with no CREATE of an ingress too.
func TestAStartOfASessionThatTakesNoRequestAsksNoIngressCreate(t *testing.T) {
	for _, c := range []struct{ name, spoil string }{
		{name: "stopped", spoil: `UPDATE sessions SET state = 'stopped', desired_state = 'stopped' WHERE id = $1`},
		{name: "stop requested", spoil: `UPDATE sessions SET desired_state = 'stopped' WHERE id = $1`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			id := e.running(t, "no-request", nil)
			update := e.appUser(t, map[entity.Type]rbac.Permission{session.Type(): rbac.PermissionUpdate})
			e.set(t, id.UUID(), c.spoil)
			_, err := e.startApp(update, id, "jupyter")
			wantKind(t, err, errcode.Conflict)
			if got := e.requestStatuses(t); len(got) != 0 || e.ingressCount(t, id) != 0 {
				t.Errorf("requests = %v with %d ingresses, want none", got, e.ingressCount(t, id))
			}
		})
	}
}

// A start that read a stopped session asked no CREATE. When the session runs under the lock it
// makes no ingress and is a conflict.
func TestAStartDoesNotMakeAnIngressOfASessionThatRunsAfterTheRead(t *testing.T) {
	e := newEnv(t)
	id := e.running(t, "runs-again", nil)
	update := e.appUser(t, map[entity.Type]rbac.Permission{session.Type(): rbac.PermissionUpdate})
	e.set(t, id.UUID(), `UPDATE sessions SET state = 'stopped', desired_state = 'stopped' WHERE id = $1`)
	holder := e.holdSession(t, id)
	if _, err := holder.Exec(t.Context(), `UPDATE sessions SET state = 'running', desired_state = 'running' WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.startApp(update, id, "jupyter")
		done <- err
	}()
	e.waitForLocks(t, 1)
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantKind(t, <-done, errcode.Conflict)
	if got := e.requestStatuses(t); len(got) != 0 || e.ingressCount(t, id) != 0 {
		t.Errorf("requests = %v with %d ingresses, want none", got, e.ingressCount(t, id))
	}
}
