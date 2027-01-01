package entitysharestore_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	entitysharestore "github.com/lablup/backend.ai/internal/store/api/entityshare"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// backend is what an ingress opens: an app of a session, a port of a deployment, or neither.
type backend struct {
	app  *string
	port *int32
}

// ingressOfBackend adds an ingress of the target and its backend.
func (f *fixture) ingressOfBackend(t *testing.T, project, target entity.RuntimeID, of backend) entity.RuntimeID {
	t.Helper()
	ing := f.insertIngress(t, project, target)
	exec(t, f.pool, `INSERT INTO ingress_backends (entity_type, entity_id, app_name, port, ingress_id) VALUES ($1, $2, $3, $4, $5)`,
		string(target.Type), target.UUID, of.app, of.port, ing.UUID)
	return ing
}

// insertSession adds a session of the name and its node in the project.
func (f *fixture) insertSession(t *testing.T, project entity.RuntimeID, name string) entity.RuntimeID {
	t.Helper()
	ses := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		// The rows the session refers to are left out.
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id,
				state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ($1, $2, 'interactive', 0, 1, gen_random_uuid(), $3, $4, 'running', 'strict', '{}', 'running', now(), now())`,
			ses.UUID, name, project.UUID, f.sharer.UUID())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.provision(t, project, ses)
	return ses
}

// statements counts the statements run on a connection.
type statements struct{ n atomic.Int64 }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	s.n.Add(1)
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// countedStore is a store of the fixture whose statements are counted.
func (f *fixture) countedStore(t *testing.T) (*entitysharestore.Store, *statements) {
	t.Helper()
	count := &statements{}
	config := f.pool.Config()
	dbtest.Trace(config, count)
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := entitysharestore.New(entitysharestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, count
}

// A share of an ingress is named after its target and its app or port, for a recipient with no
// READ of the target, with the same number of statements for one share and for several.
func TestAShareOfAnIngressIsNamedAfterItsTargetAndApp(t *testing.T) {
	f := newFixture(t)
	dep, project := f.insertDeployment(t, "ready")
	exec(t, f.pool, `UPDATE deployments SET name = 'es-deployment' WHERE id = $1`, dep.UUID)
	ses := f.insertSession(t, project, "es-session")
	store, count := f.countedStore(t)
	search := func() (map[entity.RuntimeID]*string, int64) {
		t.Helper()
		before := count.n.Load()
		res, err := store.MySearch(actorCtx(f.recipient, rbac.User), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideRecipient}})
		if err != nil {
			t.Fatalf("MySearch: %v", err)
		}
		names := map[entity.RuntimeID]*string{}
		for _, v := range res.Items {
			names[v.Target] = v.TargetName
		}
		return names, count.n.Load() - before
	}

	port := f.ingressOfBackend(t, project, dep, backend{port: new(int32(8000))})
	want := map[entity.RuntimeID]string{port: "es-deployment:8000"}
	created, err := f.offerCapped(port, rbac.PermissionRead)
	if err != nil || created.TargetName == nil || *created.TargetName != "es-deployment:8000" {
		t.Fatalf("Create = %+v, %v; want the name es-deployment:8000", created, err)
	}
	// The first statements of a connection include those that prepare it.
	search()
	_, one := search()

	first := f.ingressOfBackend(t, project, dep, backend{})
	app := f.ingressOfBackend(t, project, ses, backend{app: new("jupyter")})
	want[first], want[app] = "es-deployment", "es-session:jupyter"
	for _, ing := range []entity.RuntimeID{first, app} {
		if _, err := f.offerCapped(ing, rbac.PermissionRead); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	got, several := search()
	for ing, name := range want {
		if got[ing] == nil || *got[ing] != name {
			t.Errorf("name of %s = %v, want %q", ing.UUID, got[ing], name)
		}
	}
	if one != several {
		t.Errorf("statements of one share = %d, of three = %d", one, several)
	}

	// An ingress whose deletion is wanted has no name, as a row being purged of another type.
	exec(t, f.pool, `UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, port.UUID)
	if got, _ = search(); got[port] != nil {
		t.Errorf("name of an ingress being deleted = %q, want none", *got[port])
	}
}

// An ingress whose deletion is wanted takes no offer, and a pending offer of it is accepted as
// one of another target being purged is.
func TestAnIngressBeingDeletedTakesNoOffer(t *testing.T) {
	f := newFixture(t)
	dep, project := f.insertDeployment(t, "ready")
	ing := f.ingressOfBackend(t, project, dep, backend{})
	pending, err := f.offerCapped(ing, rbac.PermissionRead)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	exec(t, f.pool, `UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, ing.UUID)
	if _, err := f.offerCapped(ing, rbac.PermissionRead); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Create = %v, want Conflict", err)
	}
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), pending.ID); err != nil {
		t.Fatalf("Accept: %v", err)
	}
}

// An offer made while the deletion of the ingress is being requested waits for the request and
// is refused.
func TestAnOfferWaitsForARequestToDeleteTheIngress(t *testing.T) {
	f := newFixture(t)
	dep, project := f.insertDeployment(t, "ready")
	ing := f.ingressOfBackend(t, project, dep, backend{})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	request, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = request.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := request.Exec(ctx, `UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, ing.UUID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var offerErr error
	var done atomic.Bool
	func() {
		defer wg.Wait()
		defer func() { _ = request.Commit(ctx) }()
		wg.Go(func() {
			defer done.Store(true)
			_, offerErr = f.offerCapped(ing, rbac.PermissionRead)
		})
		for waiting := 0; waiting == 0 && !done.Load(); {
			err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
			if err != nil {
				t.Fatal(err)
			}
		}
	}()
	if !errors.Is(offerErr, errcode.Conflict) {
		t.Fatalf("offer = %v, want Conflict", offerErr)
	}
}
