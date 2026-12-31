package ingressgatewaystore_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// targets are a deployment and a session owner the frontends of a test point at.
type targets struct {
	domain  entity.DomainID
	project entity.ProjectID
	user    entity.UserID
}

// resourceGroup makes a resource group of the cluster.
func (e *env) resourceGroup(t *testing.T, name string, cluster entity.ExecutionEnvironmentID) entity.ResourceGroupID {
	t.Helper()
	return entity.NewID[entity.ResourceGroupKind](e.id(t, `WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id)
		INSERT INTO resource_groups (name, execution_environment_id, scheduling_profile_id) SELECT $1, $2, p.id FROM p RETURNING id`, name, cluster.UUID()))
}

func (e *env) targets(t *testing.T) targets {
	t.Helper()
	d := seed.NewDomain(t, e.pool, seed.Domain{})
	p := seed.NewProject(t, e.pool, seed.Project{Domain: d})
	return targets{domain: d, project: p, user: seed.NewUser(t, e.pool, seed.User{Domain: d})}
}

// frontend is a frontend the test writes itself on the target of a new deployment or session
// of a resource group.
type frontend struct {
	group         ingressgatewaygroupid.IngressGatewayGroupID
	resourceGroup entity.ResourceGroupID
	session       bool
	state         string
	previous      ingressgatewaygroupid.IngressGatewayGroupID
}

// insertFrontend writes the frontend with its name and port claims in tx.
func insertFrontend(ctx context.Context, tx pgx.Tx, o targets, f frontend) (uuid.UUID, error) {
	id, target, backend := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	name, port := strings.ReplaceAll(id.String(), "-", ""), 443
	kind, app := "deployment", (*string)(nil)
	insert := `INSERT INTO deployments (id, name, domain_id, project_id, owner_id, resource_group_id, replica_count, desired_replica_count, desired_state, state, state_changed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, 1, 'ready', 'ready', now(), now())`
	if f.session {
		s := "jupyter"
		kind, app = "session", &s
		insert = `INSERT INTO sessions (id, name, project_id, resource_group_id, session_type, tier, cluster_size, state, desired_state, agent_selection_policy, handler_options, state_changed_at, updated_at)
		SELECT $1, $2, $4, $6, 'interactive', 1, 1, 'running', 'running', 'strict', '{}', now(), now() WHERE $3::uuid IS NOT NULL AND $5::uuid IS NOT NULL`
	}
	if _, err := tx.Exec(ctx, insert, target, name, o.domain.UUID(), o.project.UUID(), o.user.UUID(), f.resourceGroup.UUID()); err != nil {
		return id, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, kind, target); err != nil {
		return id, err
	}
	if _, err := tx.Exec(ctx, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ($2, $3) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id) SELECT $1::uuid, entity_type, entity_id, $4::text, id FROM i`, backend, kind, target, app); err != nil {
		return id, err
	}
	// A registration of an ingress gateway adds its node to the ingresses that use the group.
	if _, err := tx.Exec(ctx, `INSERT INTO virtual_entities (entity_type, entity_id)
		SELECT 'ingress', ingress_id FROM ingress_backends WHERE id = $1`, backend); err != nil {
		return id, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, url, state, failure_reason, changed_at)
VALUES ($1, (SELECT ingress_id FROM ingress_backends WHERE id = $2), $3, $4, $5, 'https://old', $6::varchar, CASE WHEN $6::varchar = 'failed' THEN 'no ingress_gateway' END, 'epoch')`,
		id, backend, f.group.UUID(), name, port, f.state); err != nil {
		return id, err
	}
	claims := []ingressgatewaygroupid.IngressGatewayGroupID{f.group}
	if !f.previous.IsZero() {
		claims = append(claims, f.previous)
		if _, err := tx.Exec(ctx, `UPDATE ingress_frontends SET previous_ingress_gateway_group_id = $2, previous_subdomain = $3, previous_port = $4 WHERE id = $1`,
			id, f.previous.UUID(), name, port); err != nil {
			return id, err
		}
	}
	for _, g := range claims {
		if _, err := tx.Exec(ctx, `INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) VALUES ($1, $2, $3)`, g.UUID(), name, id); err != nil {
			return id, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) VALUES ($1, $2, $3)`, g.UUID(), port, id); err != nil {
			return id, err
		}
	}
	return id, nil
}

// state is the state and the failure reason of a frontend.
func (e *env) state(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := e.pool.QueryRow(t.Context(), `SELECT state || ':' || COALESCE(failure_reason, '') || ':' || url FROM ingress_frontends WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// scene is a registered group with two clusters, and frontends around them.
type scene struct {
	web, other       ingressgatewaygroupid.IngressGatewayGroupID
	here, there      entity.ExecutionEnvironmentID
	pended, excluded map[string]uuid.UUID
}

func (e *env) scene(t *testing.T) scene {
	t.Helper()
	s := scene{
		web: e.group(t, "web"), other: e.group(t, "other"),
		here: e.cluster(t, "cluster-a", "backend-ai"), there: e.cluster(t, "cluster-b", "backend-ai"),
	}
	here, there := e.resourceGroup(t, "rg-a", s.here), e.resourceGroup(t, "rg-b", s.there)
	o := e.targets(t)
	write := func(f frontend) uuid.UUID {
		var id uuid.UUID
		err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) (err error) {
			id, err = insertFrontend(t.Context(), tx, o, f)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	s.pended = map[string]uuid.UUID{
		"applied":        write(frontend{group: s.web, resourceGroup: here, state: "applied"}),
		"failed":         write(frontend{group: s.web, resourceGroup: here, state: "failed"}),
		"a session":      write(frontend{group: s.web, resourceGroup: here, state: "failed", session: true}),
		"previous group": write(frontend{group: s.other, previous: s.web, resourceGroup: here, state: "applied"}),
	}
	s.excluded = map[string]uuid.UUID{
		"releasing":         write(frontend{group: s.web, resourceGroup: here, state: "releasing"}),
		"another group":     write(frontend{group: s.other, resourceGroup: here, state: "applied"}),
		"another cluster":   write(frontend{group: s.web, resourceGroup: there, state: "applied"}),
		"session elsewhere": write(frontend{group: s.web, resourceGroup: there, state: "applied", session: true}),
	}
	return s
}

func (e *env) wantPended(t *testing.T, step string, s scene) {
	t.Helper()
	for name, id := range s.pended {
		if got := e.state(t, id); got != "pending::https://old" {
			t.Errorf("%s: %s = %q, want pending", step, name, got)
		}
	}
	for name, id := range s.excluded {
		if got := e.state(t, id); strings.HasPrefix(got, "pending") {
			t.Errorf("%s: %s = %q, want unchanged", step, name, got)
		}
	}
}

func TestCreateAndUpdatePendFrontends(t *testing.T) {
	e := newEnv(t)
	s := e.scene(t)
	created, err := e.store.Create(e.admin, input(target{group: s.web, cluster: s.here}, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	e.wantPended(t, "create", s)

	apply := func() {
		e.exec(t, `UPDATE ingress_frontends SET state = 'applied', failure_reason = NULL WHERE state = 'pending'`)
	}
	apply()
	same, err := e.store.Update(e.admin, created.ID, ingressgateway.UpdateInput{
		Kind: new(string(ingressgateway.KindKubernetes)), Settings: json.RawMessage(`{}`),
		Gateway: &ingressgateway.Gateway{Namespace: "backend-ai", Name: "apps"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(same, created) {
		t.Errorf("an update of the same values = %+v, want %+v", same, created)
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_frontends WHERE state = 'pending'`); n != 0 {
		t.Errorf("frontends pending after an update of the same values = %d", n)
	}

	updated, err := e.store.Update(e.admin, created.ID, ingressgateway.UpdateInput{Gateway: &ingressgateway.Gateway{Namespace: "backend-ai", Name: "apps-2"}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Gateway.Name != "apps-2" || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Errorf("updated = %+v", updated)
	}
	if want := []entity.RuntimeID{created.ID.Runtime()}; !reflect.DeepEqual(e.audit.last.Targets, want) {
		t.Errorf("audit targets = %v, want %v", e.audit.last.Targets, want)
	}
	e.wantPended(t, "update", s)
}

func TestUpdateKeepsTheGatewayAfterTheNamespaceChanged(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	created, err := e.store.Create(e.admin, input(to, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE execution_environments SET namespace = 'moved'`)
	same, err := e.store.Update(e.admin, created.ID, ingressgateway.UpdateInput{Gateway: &ingressgateway.Gateway{Namespace: "backend-ai", Name: "apps"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(same, created) {
		t.Errorf("an update of the same Gateway = %+v, want %+v", same, created)
	}
	if _, err := e.store.Update(e.admin, created.ID, ingressgateway.UpdateInput{Gateway: &ingressgateway.Gateway{Namespace: "backend-ai", Name: "apps-2"}}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("another Gateway of the previous namespace = %v, want InvalidInput", err)
	}
}

func TestUpdateRefused(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	created, err := e.store.Create(e.admin, input(to, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, input(target{group: e.group(t, "other"), cluster: to.cluster}, "taken")); err != nil {
		t.Fatal(err)
	}
	gateway := func(namespace, name string) ingressgateway.UpdateInput {
		return ingressgateway.UpdateInput{Gateway: &ingressgateway.Gateway{Namespace: namespace, Name: name}}
	}
	cases := []struct {
		name string
		in   ingressgateway.UpdateInput
		want errcode.Kind
	}{
		{"a Gateway in use", gateway("backend-ai", "taken"), errcode.Conflict},
		{"a Gateway of another namespace", gateway("envoy", "apps"), errcode.InvalidInput},
		{"a Gateway name of a bad form", gateway("backend-ai", "Apps_1"), errcode.InvalidInput},
		{"an unknown kind", ingressgateway.UpdateInput{Kind: new("bare-metal")}, errcode.InvalidInput},
		{"an unknown settings key", ingressgateway.UpdateInput{Settings: json.RawMessage(`{"listener":"a"}`)}, errcode.InvalidInput},
	}
	for _, c := range cases {
		if _, err := e.store.Update(e.admin, created.ID, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s = %v, want %v", c.name, err, c.want)
		}
	}

	missing := entity.NewID[ingressgatewayid.Kind](uuid.Must(uuid.NewV7()))
	for name, in := range map[string]ingressgateway.UpdateInput{"a change": gateway("backend-ai", "x"), "an empty input": {}} {
		if _, err := e.store.Update(e.admin, missing, in); !errors.Is(err, errcode.NotFound) {
			t.Errorf("%s of a missing ingress gateway = %v, want NotFound", name, err)
		}
	}
	if _, err := e.store.Purge(e.admin, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a purge of a missing ingress gateway = %v, want NotFound", err)
	}

	d := seed.NewDomain(t, e.pool, seed.Domain{})
	for name, role := range map[string]rbac.SystemRole{"a user": rbac.User, "a monitor": rbac.Monitor} {
		ctx := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: d}), role)
		if _, err := e.store.Update(ctx, created.ID, gateway("backend-ai", "x")); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("an update by %s = %v, want Forbidden", name, err)
		}
		if _, err := e.store.Purge(ctx, created.ID); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("a purge by %s = %v, want Forbidden", name, err)
		}
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || !reflect.DeepEqual(got, created) {
		t.Errorf("after the refusals = %+v, %v", got, err)
	}
}

func TestPurge(t *testing.T) {
	e := newEnv(t)
	s := e.scene(t)
	created, err := e.store.Create(e.admin, input(target{group: s.web, cluster: s.here}, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	// Each frontend of the group in the cluster holds the ingress gateway on its own.
	held := []uuid.UUID{s.pended["applied"], s.pended["failed"], s.pended["a session"], s.pended["previous group"], s.excluded["releasing"]}
	release := func(id uuid.UUID) { e.exec(t, `DELETE FROM ingress_frontends WHERE id = $1`, id) }
	for _, id := range held {
		if _, err := e.store.Purge(e.admin, created.ID); !errors.Is(err, errcode.Conflict) {
			t.Fatalf("a purge with a frontend = %v, want Conflict", err)
		}
		release(id)
	}
	purged, err := e.store.Purge(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(purged, created) {
		t.Errorf("purged = %+v, want %+v", purged, created)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress_gateway'`); n != 0 {
		t.Errorf("graph nodes of ingress gateways = %d", n)
	}
}

// A frontend a claim writes while the purge runs is seen: the claim holds the ingress gateway group FOR
// SHARE, which the purge waits for.
func TestPurgeWaitsForAClaim(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	resourceGroup := e.resourceGroup(t, "rg-a", to.cluster)
	o := e.targets(t)
	created, err := e.store.Create(e.admin, input(to, "apps"))
	if err != nil {
		t.Fatal(err)
	}

	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM ingress_gateway_groups WHERE id = $1 FOR SHARE`, to.group.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := insertFrontend(t.Context(), tx, o, frontend{group: to.group, resourceGroup: resourceGroup, state: "pending"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var purged error
	wg.Go(func() { _, purged = e.store.Purge(e.admin, created.ID) })
	e.exec(t, `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock');
		PERFORM pg_sleep(0.01);
		PERFORM pg_stat_clear_snapshot();
	END LOOP;
	IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock') THEN
		RAISE EXCEPTION 'the purge did not wait';
	END IF;
END $$`)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if !errors.Is(purged, errcode.Conflict) {
		t.Errorf("a purge during a claim = %v, want Conflict", purged)
	}
}

// The frontends an ingress gateway pends are locked in the order of their ids, so that a writer that
// locks them in that order does not deadlock with the write of the ingress gateway.
func TestPendFrontendsInTheOrderOfTheirIDs(t *testing.T) {
	e := newEnv(t)
	web, other := e.group(t, "web"), e.group(t, "other")
	here := e.cluster(t, "cluster-a", "backend-ai")
	resourceGroup := e.resourceGroup(t, "rg-a", here)
	o := e.targets(t)
	var ids []uuid.UUID
	for range 2 {
		err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
			id, err := insertFrontend(t.Context(), tx, o, frontend{group: web, resourceGroup: resourceGroup, state: "applied"})
			ids = append(ids, id)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	low, high := ids[0], ids[1]
	// The frontend with the lower id is after the other one in the indexes and in the table.
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		for _, group := range []ingressgatewaygroupid.IngressGatewayGroupID{other, web} {
			const move = `UPDATE ingress_frontends SET ingress_gateway_group_id = $2 WHERE id = $1`
			const claim = `INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
				SELECT ingress_gateway_group_id, subdomain, id FROM ingress_frontends WHERE id = $1 ON CONFLICT DO NOTHING`
			const port = `INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
				SELECT ingress_gateway_group_id, port, id FROM ingress_frontends WHERE id = $1 ON CONFLICT DO NOTHING`
			if _, err := tx.Exec(t.Context(), move, low, group.UUID()); err != nil {
				return err
			}
			if _, err := tx.Exec(t.Context(), claim, low); err != nil {
				return err
			}
			if _, err := tx.Exec(t.Context(), port, low); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// The store runs a write again after a deadlock, so this transaction finds one first.
	if _, err := tx.Exec(t.Context(), `SET LOCAL deadlock_timeout = '10ms'`); err != nil {
		t.Fatal(err)
	}
	const lock = `SELECT FROM ingress_frontends WHERE id = $1 FOR NO KEY UPDATE`
	if _, err := tx.Exec(t.Context(), lock, low); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var created error
	wg.Go(func() { _, created = e.store.Create(e.admin, input(target{group: web, cluster: here}, "apps")) })
	e.exec(t, `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock');
		PERFORM pg_sleep(0.01);
		PERFORM pg_stat_clear_snapshot();
	END LOOP;
	IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock') THEN
		RAISE EXCEPTION 'the create did not wait';
	END IF;
END $$`)
	_, locked := tx.Exec(t.Context(), lock, high)
	if err := errors.Join(locked, tx.Commit(t.Context())); err != nil {
		t.Errorf("the writer of the frontends = %v", err)
	}
	wg.Wait()
	if created != nil {
		t.Errorf("Create = %v", created)
	}
}

// ingressesIn is the ingresses of the frontends of ids.
func (e *env) ingressesIn(t *testing.T, ids ...uuid.UUID) []string {
	t.Helper()
	return e.strings(t, `SELECT DISTINCT ingress_id::text FROM ingress_frontends WHERE id = ANY($1) ORDER BY 1`, ids)
}

// scopedIn is the ingresses the scope owns and governs.
func (e *env) scopedIn(t *testing.T, scope uuid.UUID) []string {
	t.Helper()
	return e.strings(t, `SELECT i.entity_id::text FROM virtual_entities s
		JOIN entity_memberships m ON m.virtual_entity_id = s.id AND NOT m.capped
		JOIN virtual_entities i ON i.id = m.member_entity_id AND i.entity_type = 'ingress'
		JOIN scope_bindings b ON b.virtual_entity_id = i.id AND b.scope_entity_id = s.id
		WHERE s.entity_id = $1 ORDER BY 1`, scope)
}

func (e *env) strings(t *testing.T, sql string, arg any) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), sql, arg)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGatewayCreateTakesTheIngressesOfTheGroup(t *testing.T) {
	e := newEnv(t)
	s := e.scene(t)
	// A previous address that was never written is not open.
	unwritten := s.pended["previous group"]
	o := e.targets(t)
	var closed uuid.UUID
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) (err error) {
		closed, err = insertFrontend(t.Context(), tx, o, frontend{group: s.other, previous: s.web, resourceGroup: e.resourceGroup(t, "rg-c", s.here), state: "pending"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE ingress_frontends SET url = NULL WHERE id = $1`, closed)

	created, err := e.store.Create(e.admin, input(target{group: s.web, cluster: s.here}, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	want := e.ingressesIn(t, s.pended["applied"], s.pended["failed"], s.pended["a session"], unwritten, s.excluded["releasing"])
	if got := e.scopedIn(t, created.ID.UUID()); !slices.Equal(got, want) || len(want) != 5 {
		t.Errorf("ingresses of the ingress gateway = %v, want %v", got, want)
	}
	if got := e.scopedIn(t, s.web.UUID()); len(got) != 0 {
		t.Errorf("ingresses of the ingress gateway group = %v", got)
	}

	e.exec(t, `DELETE FROM ingress_frontends`)
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.scopedIn(t, created.ID.UUID()); len(got) != 0 {
		t.Errorf("ingresses of a purged ingress gateway = %v", got)
	}
}

// createAfter starts a create of the ingress gateway while tx is open, commits tx once the create
// waits for it and returns the id of the ingress gateway.
func (e *env) createAfter(t *testing.T, tx pgx.Tx, in ingressgateway.CreateInput, waiting func()) uuid.UUID {
	t.Helper()
	var (
		wg      sync.WaitGroup
		created ingressgateway.IngressGateway
		failed  error
	)
	wg.Go(func() { created, failed = e.store.Create(e.admin, in) })
	e.exec(t, `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock');
		PERFORM pg_sleep(0.01);
		PERFORM pg_stat_clear_snapshot();
	END LOOP;
	IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock') THEN
		RAISE EXCEPTION 'the create did not wait';
	END IF;
END $$`)
	waiting()
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if failed != nil {
		t.Fatal(failed)
	}
	return created.ID.UUID()
}

// A claim holds the ingress gateway group FOR SHARE, which the create waits for, so the ingress
// of a frontend added during the create is in its scope.
func TestGatewayCreateWaitsForAClaim(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	resourceGroup := e.resourceGroup(t, "rg-a", to.cluster)
	o := e.targets(t)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM ingress_gateway_groups WHERE id = $1 FOR SHARE`, to.group.UUID()); err != nil {
		t.Fatal(err)
	}
	added, err := insertFrontend(t.Context(), tx, o, frontend{group: to.group, resourceGroup: resourceGroup, state: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	gateway := e.createAfter(t, tx, input(to, "apps"), func() {})
	if got, want := e.scopedIn(t, gateway), e.ingressesIn(t, added); !slices.Equal(got, want) {
		t.Errorf("ingresses = %v, want %v", got, want)
	}
}

// The close of a previous address locks its frontend and takes no lock of the group: the create
// waits for the frontend and reads what the close committed.
func TestGatewayCreateWaitsForTheCloseOfAPreviousAddress(t *testing.T) {
	e := newEnv(t)
	web, other := e.group(t, "web"), e.group(t, "other")
	here := e.cluster(t, "cluster-a", "backend-ai")
	resourceGroup := e.resourceGroup(t, "rg-a", here)
	o := e.targets(t)
	var moved uuid.UUID
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) (err error) {
		moved, err = insertFrontend(t.Context(), tx, o, frontend{group: other, previous: web, resourceGroup: resourceGroup, state: "applied"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `UPDATE ingress_frontends SET previous_ingress_gateway_group_id = NULL, previous_subdomain = NULL, previous_port = NULL WHERE id = $1`, moved); err != nil {
		t.Fatal(err)
	}
	gateway := e.createAfter(t, tx, input(target{group: web, cluster: here}, "apps"), func() {})
	if got := e.scopedIn(t, gateway); len(got) != 0 {
		t.Errorf("ingresses = %v, want none", got)
	}
}

// A create that waits for a change of the execution environment holds no lock of the group, which
// a claim that the change waits for may be waiting for.
func TestGatewayCreateLocksTheEnvironmentBeforeTheGroup(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM execution_environments WHERE id = $1 FOR NO KEY UPDATE`, to.cluster.UUID()); err != nil {
		t.Fatal(err)
	}
	e.createAfter(t, tx, input(to, "apps"), func() {
		if _, err := tx.Exec(t.Context(), `SELECT 1 FROM ingress_gateway_groups WHERE id = $1 FOR SHARE NOWAIT`, to.group.UUID()); err != nil {
			t.Fatal(err)
		}
	})
}
