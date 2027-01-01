package ingressfrontendstore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// env is a store over two deployments of two projects. The user reads the deployments of the
// first project only, and has no READ of the ingress gateway group and none of the ingresses
// until readIngresses. The first deployment has a pending
// frontend and a failed one in two groups, the second a pending one in the first group.
type env struct {
	pool   *pgxpool.Pool
	f      *sessionstoretest.Fixture
	store  *Store
	user   context.Context
	admin  context.Context
	userID entity.UserID

	// woken counts the wake-ups of the store.
	woken   wakeups
	project entity.ProjectID
	outside entity.ProjectID
	mine    entity.RuntimeID
	theirs  entity.RuntimeID
	public  ingressgatewaygroup.IngressGatewayGroupID
	private ingressgatewaygroup.IngressGatewayGroupID

	pending, failed, other ingressfrontendid.FrontendID
}

// wakeups is a standard.Waker that keeps the types it was told.
type wakeups []entity.Type

func (w *wakeups) Notify(t entity.Type) { *w = append(*w, t) }

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	e := &env{pool: pool, f: f}
	domain := f.Domain()
	e.userID = f.User(domain)
	e.project = f.Project(domain)
	otherProject := f.Project(domain)
	e.outside = otherProject
	e.mine = e.deployment(e.project)
	e.theirs = e.deployment(otherProject)
	e.public = e.group("web", "public", "external")
	e.private = e.group("vpn", "authenticated", "internal")
	mine := e.backend(e.mine, 8000)
	e.pending = e.frontend(frontendRow{backend: mine, group: e.public, subdomain: "a", port: 443, state: "pending"})
	e.failed = e.frontend(frontendRow{backend: mine, group: e.private, subdomain: "b", port: 8443, state: "failed", reason: new("no ingress gateway in the cluster")})
	e.other = e.frontend(frontendRow{backend: e.backend(e.theirs, 8000), group: e.public, subdomain: "c", port: 443, state: "pending"})
	f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionRead)
	s, err := New(Deps{Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: noAudit{}, Positions: writepos.New()}, Wakeup: &e.woken})
	if err != nil {
		t.Fatal(err)
	}
	e.store = s
	e.user = sessionstoretest.Actor(e.userID, rbac.User)
	e.admin = sessionstoretest.Actor(e.userID, rbac.Superadmin)
	return e
}

func (e *env) exec(sql string, args pgx.NamedArgs) {
	e.f.T.Helper()
	if _, err := e.pool.Exec(e.f.T.Context(), sql, args); err != nil {
		e.f.T.Fatalf("%s: %v", sql, err)
	}
}

// ingressIn puts the ingress of the frontend in the permission graph of the project.
func (e *env) ingressIn(project entity.ProjectID, frontend ingressfrontendid.FrontendID) ingress.IngressID {
	var id ingress.IngressID
	if err := e.pool.QueryRow(e.f.T.Context(), `SELECT ingress_id FROM ingress_frontends WHERE id = $1`, frontend.UUID()).Scan(&id); err != nil {
		e.f.T.Fatal(err)
	}
	e.f.Provision(id.Runtime(), project.Runtime())
	return id
}

// readIngresses puts the ingresses of newEnv in their projects and gives the user the READ of
// the ingresses of the first project.
func (e *env) readIngresses() {
	// pending and failed are of one ingress.
	e.ingressIn(e.project, e.pending)
	e.ingressIn(e.outside, e.other)
	e.allow(rbac.PermissionRead)
}

// allowGroup gives the user the READ of the group.
func (e *env) allowGroup(group ingressgatewaygroup.IngressGatewayGroupID) {
	e.f.Grant(e.userID, group.Runtime(), ingressgatewaygroup.Kind{}.Type(), rbac.PermissionRead)
	e.f.Share(group.Runtime(), e.userID, rbac.PermissionRead)
}

// deployment makes the permission graph node of a deployment of the project, which is all the
// reads of a frontend need of it.
func (e *env) deployment(project entity.ProjectID) entity.RuntimeID {
	id := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	e.f.Provision(id, project.Runtime())
	return id
}

func (e *env) group(name, purpose, network string) ingressgatewaygroup.IngressGatewayGroupID {
	id := entity.NewID[ingressgatewaygroup.Kind](uuid.Must(uuid.NewV7()))
	e.exec(`INSERT INTO ingress_gateway_groups (id, name, purpose, network) VALUES (@id, @name, @purpose, @network)`,
		pgx.NamedArgs{"id": id.UUID(), "name": name, "purpose": purpose, "network": network})
	e.f.Provision(id.Runtime())
	return id
}

func (e *env) backend(target entity.RuntimeID, port int) ingressfrontendid.BackendID {
	id := entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES (@type, @entity) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, port, ingress_id) SELECT @id::uuid, entity_type, entity_id, @port::integer, id FROM i`,
		pgx.NamedArgs{"id": id.UUID(), "type": string(target.Type), "entity": target.UUID, "port": port})
	return id
}

type frontendRow struct {
	backend   ingressfrontendid.BackendID
	group     ingressgatewaygroup.IngressGatewayGroupID
	subdomain string
	port      int
	state     string
	reason    *string
}

// frontend inserts a frontend with the rows that hold its name and port.
func (e *env) frontend(r frontendRow) ingressfrontendid.FrontendID {
	id := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH f AS (
			INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, state, failure_reason)
			VALUES (@id, (SELECT ingress_id FROM ingress_backends WHERE id = @backend), @group, @subdomain, @port, @state, @reason) RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT @group, @subdomain, id FROM f)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT @group, @port, id FROM f`,
		pgx.NamedArgs{"id": id.UUID(), "backend": r.backend.UUID(), "group": r.group.UUID(), "subdomain": r.subdomain, "port": r.port, "state": r.state, "reason": r.reason})
	return id
}

func ids(res query.Result[ingressfrontend.FrontendInfo]) []ingressfrontendid.FrontendID {
	out := make([]ingressfrontendid.FrontendID, len(res.Items))
	for i, item := range res.Items {
		out[i] = item.ID
	}
	return out
}

func byPort() []query.Order[ingressfrontend.OrderField] {
	return []query.Order[ingressfrontend.OrderField]{{Field: ingressfrontend.OrderPort, Direction: query.Asc}}
}

func TestReadsOfTheIngress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.readIngresses()
	res, err := e.store.SearchOfTarget(e.user, e.mine, ingressfrontend.SearchInput{Order: byPort()})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].ID != e.pending || res.Items[1].ID != e.failed {
		t.Fatalf("SearchOfTarget = %+v, %v; want the two frontends of the deployment", res, err)
	}
	first := res.Items[0]
	want := ingressfrontend.Group{ID: e.public, Name: "web", Purpose: ingressfrontend.GroupPurposePublic, Network: ingressfrontend.GroupNetworkExternal}
	if first.Group != want || first.State != ingressfrontend.StatePending || first.FailureReason != nil {
		t.Fatalf("pending frontend = %+v; want the values of the group and no reason", first)
	}
	if first.Target != e.mine || first.TargetPort == nil || *first.TargetPort != 8000 || first.Subdomain != "a" || first.Port != 443 || first.URL != nil {
		t.Fatalf("pending frontend = %+v; want the address of the backend of the deployment", first)
	}
	got, err := e.store.GetFrontend(e.user, e.failed)
	if err != nil || got.State != ingressfrontend.StateFailed || got.FailureReason == nil || *got.FailureReason != "no ingress gateway in the cluster" {
		t.Fatalf("GetFrontend of the failed frontend = %+v, %v; want the reason", got, err)
	}
	state := ingressfrontend.StateFailed
	res, err = e.store.SearchOfTarget(e.user, e.mine, ingressfrontend.SearchInput{
		Filter: ingressfrontend.Filter{State: &query.EnumFilter[ingressfrontend.State]{Equals: &state}},
	})
	if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != e.failed {
		t.Fatalf("SearchOfTarget by state = %v, %v; want the failed one", ids(res), err)
	}
}

// The READ of the target alone reads no frontend.
func TestTheReadOfTheTargetReadsNoFrontend(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	res, err := e.store.SearchOfTarget(e.user, e.mine, ingressfrontend.SearchInput{})
	if err != nil || res.Total != 0 || len(res.Items) != 0 {
		t.Fatalf("SearchOfTarget without the READ of the ingress = %v, %v; want an empty page", ids(res), err)
	}
	if _, err := e.store.GetFrontend(e.user, e.pending); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("GetFrontend without the READ of the ingress = %v, want invalid input", err)
	}
}

// A target or an ingress the user may not read and one that does not exist answer the same.
func TestReadsAreRefusedWithoutTheRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.readIngresses()
	missing := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	for name, target := range map[string]entity.RuntimeID{"unreadable": e.theirs, "missing": missing} {
		if _, err := e.store.SearchOfTarget(e.user, target, ingressfrontend.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("SearchOfTarget of a %s deployment = %v, want forbidden", name, err)
		}
	}
	absent := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	_, refused := e.store.GetFrontend(e.user, e.other)
	_, miss := e.store.GetFrontend(e.user, absent)
	if !errors.Is(refused, errcode.InvalidInput) || !errors.Is(miss, errcode.InvalidInput) || refused.Error() != miss.Error() || !strings.Contains(refused.Error(), "ingress_frontend") {
		t.Fatalf("GetFrontend unreadable = %v, missing = %v; want the same invalid input of the frontend", refused, miss)
	}
	if _, err := e.store.GetFrontend(e.admin, absent); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("GetFrontend of a missing id as a superadmin = %v, want not found", err)
	}
}

func TestSearchOfGroup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if _, err := e.store.SearchOfGroup(e.user, e.public, ingressfrontend.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("SearchOfGroup without the READ of the group = %v, want forbidden", err)
	}
	// The use of the group is allowed to the project and then stopped: the frontend stays.
	relation := pgx.NamedArgs{"group": e.public.UUID(), "project": e.project.UUID()}
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES (@group, 'project', @project)`, relation)
	e.exec(`DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @group AND entity_id = @project`, relation)
	res, err := e.store.SearchOfGroup(e.admin, e.public, ingressfrontend.SearchInput{Order: []query.Order[ingressfrontend.OrderField]{{Field: ingressfrontend.OrderSubdomain, Direction: query.Asc}}})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].ID != e.pending || res.Items[1].ID != e.other {
		t.Fatalf("SearchOfGroup as a superadmin = %v, %v; want both deployments", ids(res), err)
	}

	e.allowGroup(e.public)
	e.readIngresses()
	res, err = e.store.SearchOfGroup(e.user, e.public, ingressfrontend.SearchInput{Page: query.Page{Limit: new(1)}})
	if err != nil || res.Total != 1 || res.HasNext || len(res.Items) != 1 || res.Items[0].ID != e.pending {
		t.Fatalf("SearchOfGroup = %+v, %v; want the frontend of the readable ingress alone", res, err)
	}
}

func TestOrdersAreServedByAnIndex(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	searchtest.CheckOrderIndexes(t, e.pool, e.store.spec, e.store.orders)
	searchtest.CheckOrderIndexes(t, e.pool, e.store.ingressSpec, e.store.ingressOrders)
}

// sessionFrontend makes the permission graph node of a session of the project and a frontend of one of
// its apps in the public group.
func (e *env) sessionFrontend(project entity.ProjectID, session uuid.UUID) ingressfrontendid.FrontendID {
	target := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: session}
	e.f.Provision(target, project.Runtime())
	backend := entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES (@type, @entity) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id) SELECT @id::uuid, entity_type, entity_id, 'jupyter', id FROM i`,
		pgx.NamedArgs{"id": backend.UUID(), "type": string(target.Type), "entity": target.UUID})
	return e.frontend(frontendRow{backend: backend, group: e.public, subdomain: "d", port: 443, state: "pending"})
}

func bySubdomain() []query.Order[ingressfrontend.OrderField] {
	return []query.Order[ingressfrontend.OrderField]{{Field: ingressfrontend.OrderSubdomain, Direction: query.Asc}}
}

// The frontend of an ingress the user may not read is left out, and one shared with the user is
// listed.
func TestSearchOfGroupDecidesByTheIngress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	session := e.sessionFrontend(e.project, e.mine.UUID)
	of := e.ingressIn(e.outside, session)
	e.allowGroup(e.public)
	e.readIngresses()
	res, err := e.store.SearchOfGroup(e.user, e.public, ingressfrontend.SearchInput{})
	if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != e.pending {
		t.Fatalf("SearchOfGroup without the READ of the ingress = %v, %v; want the deployment alone", ids(res), err)
	}
	e.f.Grant(e.userID, e.userID.Runtime(), ingress.Kind{}.Type(), rbac.PermissionRead)
	e.f.Share(of.Runtime(), e.userID, rbac.PermissionRead)
	res, err = e.store.SearchOfGroup(e.user, e.public, ingressfrontend.SearchInput{Order: bySubdomain()})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].ID != e.pending || res.Items[1].ID != session {
		t.Fatalf("SearchOfGroup = %v, %v; want the deployment and the session", ids(res), err)
	}
	if got := res.Items[1]; got.AppName == nil || *got.AppName != "jupyter" || got.TargetPort != nil {
		t.Fatalf("session frontend = %+v; want the app and no port", got)
	}
}

func TestMonitorReadsEveryFrontend(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.readIngresses()
	monitor := sessionstoretest.Actor(e.userID, rbac.Monitor)
	res, err := e.store.SearchOfGroup(monitor, e.public, ingressfrontend.SearchInput{Order: bySubdomain()})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].ID != e.pending || res.Items[1].ID != e.other {
		t.Fatalf("SearchOfGroup as a monitor = %v, %v; want both deployments", ids(res), err)
	}
	res, err = e.store.SearchOfTarget(monitor, e.theirs, ingressfrontend.SearchInput{})
	if err != nil || res.Total != 1 {
		t.Fatalf("SearchOfTarget as a monitor = %v, %v; want one", ids(res), err)
	}
	if _, err := e.store.GetFrontend(monitor, e.other); err != nil {
		t.Fatalf("GetFrontend as a monitor = %v", err)
	}
}

// Or and Not of a filter stay within the group or the target searched.
func TestNestedFiltersKeepTheParent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.allowGroup(e.public)
	e.readIngresses()
	subdomain := func(name string) ingressfrontend.Filter {
		return ingressfrontend.Filter{Subdomain: &query.StringFilter{Equals: &name}}
	}
	or := ingressfrontend.Filter{Or: []ingressfrontend.Filter{subdomain("a"), subdomain("b"), subdomain("c")}}
	not := ingressfrontend.Filter{Not: []ingressfrontend.Filter{subdomain("a")}}
	for name, c := range map[string]struct {
		ctx    context.Context
		target bool
		filter ingressfrontend.Filter
		want   []ingressfrontendid.FrontendID
	}{
		"or of the group":          {ctx: e.admin, filter: or, want: []ingressfrontendid.FrontendID{e.pending, e.other}},
		"not of the group":         {ctx: e.admin, filter: not, want: []ingressfrontendid.FrontendID{e.other}},
		"or of the readable ones":  {ctx: e.user, filter: or, want: []ingressfrontendid.FrontendID{e.pending}},
		"not of the readable ones": {ctx: e.user, filter: not, want: []ingressfrontendid.FrontendID{}},
		"or of the target":         {ctx: e.user, target: true, filter: or, want: []ingressfrontendid.FrontendID{e.pending, e.failed}},
		"not of the target":        {ctx: e.user, target: true, filter: not, want: []ingressfrontendid.FrontendID{e.failed}},
	} {
		in := ingressfrontend.SearchInput{Filter: c.filter, Order: bySubdomain()}
		var res query.Result[ingressfrontend.FrontendInfo]
		var err error
		if c.target {
			res, err = e.store.SearchOfTarget(c.ctx, e.mine, in)
		} else {
			res, err = e.store.SearchOfGroup(c.ctx, e.public, in)
		}
		if err != nil || res.Total != len(c.want) || !slices.Equal(ids(res), c.want) {
			t.Errorf("%s = %v, total %d, %v; want %v", name, ids(res), res.Total, err, c.want)
		}
	}
}

// deploymentRow writes the row of a deployment whose node exists, which names its project.
func (e *env) deploymentRow(id entity.RuntimeID, project entity.ProjectID, group entity.ResourceGroupID) {
	e.exec(`INSERT INTO deployments
		(id, name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		SELECT @id, 'd-'||gen_random_uuid()::text, p.domain_id, p.id, @group, @owner, 'ready', 'ready', now(), 1, now()
		FROM projects p WHERE p.id = @project`,
		pgx.NamedArgs{"id": id.UUID, "project": project.UUID(), "group": group.UUID(), "owner": e.userID.UUID()})
}

// appFrontend writes a frontend of one app of the session.
func (e *env) appFrontend(session entity.SessionID, r frontendRow) ingressfrontendid.FrontendID {
	r.backend = entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', @entity) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id) SELECT @id::uuid, entity_type, entity_id, 'jupyter', id FROM i`,
		pgx.NamedArgs{"id": r.backend.UUID(), "entity": session.UUID()})
	return e.frontend(r)
}

// The project has the two frontends of its deployment and one of each of two sessions. The
// other project has a deployment and a session in the same groups.
func TestSearchOfProject(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	domain := e.f.Domain()
	rg := e.f.Group("rg")
	otherProject := e.f.Project(domain)
	e.deploymentRow(e.mine, e.project, rg)
	e.deploymentRow(e.theirs, otherProject, rg)
	session := func(project entity.ProjectID) entity.SessionID {
		return e.f.Session(sessionstoretest.SessionSpec{Project: project, User: e.userID, Group: rg})
	}
	shared, hidden := session(e.project), session(e.project)
	ofShared := e.appFrontend(shared, frontendRow{group: e.public, subdomain: "d", port: 444, state: "applied"})
	ofHidden := e.appFrontend(hidden, frontendRow{group: e.private, subdomain: "e", port: 445, state: "failed"})
	e.appFrontend(session(otherProject), frontendRow{group: e.public, subdomain: "f", port: 446, state: "applied"})
	e.readIngresses()
	// The ingresses of the sessions are in no project of a role of the user.
	sharedIngress := e.ingressIn(e.outside, ofShared)
	e.ingressIn(e.outside, ofHidden)

	missing := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	for name, project := range map[string]entity.ProjectID{"unreadable": e.project, "missing": missing} {
		if _, err := e.store.SearchOfProject(e.user, project, ingressfrontend.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("SearchOfProject of a %s project = %v, want forbidden", name, err)
		}
	}
	e.f.Grant(e.userID, e.project.Runtime(), entity.ProjectKind{}.Type(), rbac.PermissionRead)
	// The ingress of one session is shared with the user.
	e.f.Grant(e.userID, e.userID.Runtime(), ingress.Kind{}.Type(), rbac.PermissionRead)
	e.f.Share(sharedIngress.Runtime(), e.userID, rbac.PermissionRead)

	sessionType, deploymentType := "session", "deployment"
	public, authenticated := ingressfrontend.GroupPurposePublic, ingressfrontend.GroupPurposeAuthenticated
	failed := ingressfrontend.StateFailed
	targetType := func(name *string) ingressfrontend.Filter {
		return ingressfrontend.Filter{EntityType: &query.StringFilter{Equals: name}}
	}
	purpose := func(p *ingressfrontend.GroupPurpose) ingressfrontend.Filter {
		return ingressfrontend.Filter{IngressGatewayGroupPurpose: &query.EnumFilter[ingressfrontend.GroupPurpose]{Equals: p}}
	}
	all := []ingressfrontendid.FrontendID{e.pending, e.failed, ofShared, ofHidden}
	for name, c := range map[string]struct {
		ctx    context.Context
		filter ingressfrontend.Filter
		want   []ingressfrontendid.FrontendID
	}{
		"readable ones": {ctx: e.user, want: all[:3]},
		"superadmin":    {ctx: e.admin, want: all},
		"sessions":      {ctx: e.user, filter: targetType(&sessionType), want: []ingressfrontendid.FrontendID{ofShared}},
		"deployments":   {ctx: e.admin, filter: targetType(&deploymentType), want: all[:2]},
		"public groups": {ctx: e.admin, filter: purpose(&public), want: []ingressfrontendid.FrontendID{e.pending, ofShared}},
		"not public":    {ctx: e.admin, filter: ingressfrontend.Filter{Not: []ingressfrontend.Filter{purpose(&public)}}, want: []ingressfrontendid.FrontendID{e.failed, ofHidden}},
		"three filters": {ctx: e.admin, filter: ingressfrontend.Filter{
			EntityType:                 &query.StringFilter{Equals: &deploymentType},
			IngressGatewayGroupPurpose: &query.EnumFilter[ingressfrontend.GroupPurpose]{Equals: &authenticated},
			State:                      &query.EnumFilter[ingressfrontend.State]{Equals: &failed},
		}, want: []ingressfrontendid.FrontendID{e.failed}},
	} {
		res, err := e.store.SearchOfProject(c.ctx, e.project, ingressfrontend.SearchInput{Filter: c.filter, Order: bySubdomain()})
		if err != nil || res.Total != len(c.want) || !slices.Equal(ids(res), c.want) {
			t.Errorf("%s = %v, total %d, %v; want %v", name, ids(res), res.Total, err, c.want)
		}
	}

	res, err := e.store.SearchOfProject(e.user, e.project, ingressfrontend.SearchInput{Order: bySubdomain(), Page: query.Page{Limit: new(1), Offset: new(1)}})
	if err != nil || res.Total != 3 || !res.HasNext || !res.HasPrevious || !slices.Equal(ids(res), all[1:2]) {
		t.Fatalf("second page = %+v, %v; want the second of three", res, err)
	}
}
