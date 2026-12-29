package ingressfrontendstore

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// env is a store over two deployments of two projects. The user reads the deployments of the
// first project only, and has no READ of the ingress group. The first deployment has a pending
// frontend and a failed one in two groups, the second a pending one in the first group.
type env struct {
	pool   *pgxpool.Pool
	f      *sessionstoretest.Fixture
	store  *Store
	user   context.Context
	admin  context.Context
	userID entity.UserID

	project entity.ProjectID
	mine    entity.RuntimeID
	theirs  entity.RuntimeID
	public  ingressgroup.IngressGroupID
	private ingressgroup.IngressGroupID

	pending, failed, other ingressfrontendid.FrontendID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	e := &env{pool: pool, f: f}
	domain := f.Domain()
	e.userID = f.User(domain)
	e.project = f.Project(domain)
	otherProject := f.Project(domain)
	e.mine = e.deployment(e.project)
	e.theirs = e.deployment(otherProject)
	e.public = e.group("web", "public", "external")
	e.private = e.group("vpn", "authenticated", "internal")
	mine := e.backend(e.mine, 8000)
	e.pending = e.frontend(frontendRow{backend: mine, group: e.public, subdomain: "a", port: 443, state: "pending"})
	e.failed = e.frontend(frontendRow{backend: mine, group: e.private, subdomain: "b", port: 8443, state: "failed", reason: new("no ingress in the cluster")})
	e.other = e.frontend(frontendRow{backend: e.backend(e.theirs, 8000), group: e.public, subdomain: "c", port: 443, state: "pending"})
	f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionRead)
	s, err := New(Deps{Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: noAudit{}, Positions: writepos.New()})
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

// deployment makes the permission graph node of a deployment of the project, which is all the
// reads of a frontend need of it.
func (e *env) deployment(project entity.ProjectID) entity.RuntimeID {
	id := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	e.f.Provision(id, project.Runtime())
	return id
}

func (e *env) group(name, purpose, network string) ingressgroup.IngressGroupID {
	id := entity.NewID[ingressgroup.Kind](uuid.Must(uuid.NewV7()))
	e.exec(`INSERT INTO ingress_groups (id, name, purpose, network) VALUES (@id, @name, @purpose, @network)`,
		pgx.NamedArgs{"id": id.UUID(), "name": name, "purpose": purpose, "network": network})
	e.f.Provision(id.Runtime())
	return id
}

func (e *env) backend(target entity.RuntimeID, port int) ingressfrontendid.BackendID {
	id := entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`INSERT INTO ingress_backends (id, entity_type, entity_id, port) VALUES (@id, @type, @entity, @port)`,
		pgx.NamedArgs{"id": id.UUID(), "type": string(target.Type), "entity": target.UUID, "port": port})
	return id
}

type frontendRow struct {
	backend   ingressfrontendid.BackendID
	group     ingressgroup.IngressGroupID
	subdomain string
	port      int
	state     string
	reason    *string
}

// frontend inserts a frontend with the rows that hold its name and port.
func (e *env) frontend(r frontendRow) ingressfrontendid.FrontendID {
	id := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH f AS (
			INSERT INTO ingress_frontends (id, ingress_backend_id, ingress_group_id, subdomain, port, state, failure_reason)
			VALUES (@id, @backend, @group, @subdomain, @port, @state, @reason) RETURNING id),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_group_id, subdomain, ingress_frontend_id) SELECT @group, @subdomain, id FROM f)
		INSERT INTO ingress_frontend_ports (ingress_group_id, port, ingress_frontend_id) SELECT @group, @port, id FROM f`,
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

var byPort = []query.Order[ingressfrontend.OrderField]{{Field: ingressfrontend.OrderPort, Direction: query.Asc}}

func TestReadsOfTheTarget(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	res, err := e.store.SearchOfTarget(e.user, e.mine, ingressfrontend.SearchInput{Order: byPort})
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
	if err != nil || got.State != ingressfrontend.StateFailed || got.FailureReason == nil || *got.FailureReason != "no ingress in the cluster" {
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

// A target the user may not read and one that does not exist answer the same.
func TestReadsAreRefusedWithoutTheReadOfTheTarget(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	missing := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	for name, target := range map[string]entity.RuntimeID{"unreadable": e.theirs, "missing": missing} {
		if _, err := e.store.SearchOfTarget(e.user, target, ingressfrontend.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("SearchOfTarget of a %s deployment = %v, want forbidden", name, err)
		}
	}
	absent := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	_, refused := e.store.GetFrontend(e.user, e.other)
	_, miss := e.store.GetFrontend(e.user, absent)
	if !errors.Is(refused, errcode.InvalidInput) || !errors.Is(miss, errcode.InvalidInput) || refused.Error() != miss.Error() {
		t.Fatalf("GetFrontend unreadable = %v, missing = %v; want the same invalid input", refused, miss)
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
	e.exec(`INSERT INTO entity_ingress_group_relations (ingress_group_id, entity_type, entity_id) VALUES (@group, 'project', @project)`, relation)
	e.exec(`DELETE FROM entity_ingress_group_relations WHERE ingress_group_id = @group AND entity_id = @project`, relation)
	res, err := e.store.SearchOfGroup(e.admin, e.public, ingressfrontend.SearchInput{Order: []query.Order[ingressfrontend.OrderField]{{Field: ingressfrontend.OrderSubdomain, Direction: query.Asc}}})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].ID != e.pending || res.Items[1].ID != e.other {
		t.Fatalf("SearchOfGroup as a superadmin = %v, %v; want both deployments", ids(res), err)
	}

	e.f.Grant(e.userID, e.public.Runtime(), ingressgroup.Kind{}.Type(), rbac.PermissionRead)
	e.f.Share(e.public.Runtime(), e.userID, rbac.PermissionRead)
	res, err = e.store.SearchOfGroup(e.user, e.public, ingressfrontend.SearchInput{Page: query.Page{Limit: new(1)}})
	if err != nil || res.Total != 1 || res.HasNext || len(res.Items) != 1 || res.Items[0].ID != e.pending {
		t.Fatalf("SearchOfGroup = %+v, %v; want the frontend of the readable deployment alone", res, err)
	}
}
