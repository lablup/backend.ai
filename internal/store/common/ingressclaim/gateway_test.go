package ingressclaim_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// cluster makes a resource group of a new execution environment for the targets and returns the
// environment.
func (e *env) cluster(name string, targets ...entity.RuntimeID) uuid.UUID {
	e.t.Helper()
	var cluster, resourceGroup uuid.UUID
	err := e.pool.QueryRow(e.t.Context(), `WITH c AS (INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id),
		p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id),
		rg AS (INSERT INTO resource_groups (name, execution_environment_id, scheduling_profile_id) SELECT $1, c.id, p.id FROM c, p RETURNING id, execution_environment_id)
		SELECT execution_environment_id, id FROM rg`, name).Scan(&cluster, &resourceGroup)
	if err != nil {
		e.t.Fatal(err)
	}
	err = dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		for _, target := range targets {
			if _, err := tx.Exec(ctx, `UPDATE `+map[entity.Type]string{
				entity.DeploymentKind{}.Type(): "deployments", entity.SessionKind{}.Type(): "sessions",
			}[target.Type]+` SET resource_group_id = $1 WHERE id = $2`, resourceGroup, target.UUID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return cluster
}

// gateway makes a kubernetes ingress gateway of the group in the cluster with its graph node.
func (e *env) gateway(group entity.RuntimeID, cluster uuid.UUID) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.t.Context(), `INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, 'kubernetes', 'bai', 'gw-' || gen_random_uuid()) RETURNING id`, group.UUID, cluster).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress_gateway', $1)`, id)
	return id
}

func (e *env) ingressOf(frontend uuid.UUID) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.t.Context(), `SELECT ingress_id FROM ingress_frontends WHERE id = $1`, frontend).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// wantScopes checks that the ingress gateways both own and govern the ingress and no other one
// does, and that its project and user still do.
func (e *env) wantScopes(when string, ingress uuid.UUID, gateways ...uuid.UUID) {
	e.t.Helper()
	read := func(sql string) []uuid.UUID {
		rows, err := e.pool.Query(e.t.Context(), sql, ingress)
		if err != nil {
			e.t.Fatal(err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			e.t.Fatal(err)
		}
		return ids
	}
	want := slices.SortedFunc(slices.Values(gateways), func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	for what, sql := range map[string]string{
		"own": `SELECT s.entity_id FROM entity_memberships m JOIN virtual_entities s ON s.id = m.virtual_entity_id
			JOIN virtual_entities i ON i.id = m.member_entity_id
			WHERE i.entity_type = 'ingress' AND i.entity_id = $1 AND s.entity_type = 'ingress_gateway' ORDER BY s.entity_id`,
		"govern": `SELECT s.entity_id FROM scope_bindings b JOIN virtual_entities s ON s.id = b.scope_entity_id
			JOIN virtual_entities i ON i.id = b.virtual_entity_id
			WHERE i.entity_type = 'ingress' AND i.entity_id = $1 AND s.entity_type = 'ingress_gateway' ORDER BY s.entity_id`,
	} {
		if got := read(sql); !slices.Equal(got, want) {
			e.t.Errorf("%s: %s = %v, want %v", when, what, got, want)
		}
	}
	if n := len(read(`SELECT s.entity_id FROM entity_memberships m JOIN virtual_entities s ON s.id = m.virtual_entity_id
		JOIN virtual_entities i ON i.id = m.member_entity_id WHERE i.entity_id = $1 AND s.entity_type IN ('project', 'user')`)); n != 2 {
		e.t.Errorf("%s: project and user = %d, want 2", when, n)
	}
}

// marked runs f in a transaction and reports whether it changed a permission.
func (e *env) marked(f func(context.Context, pgx.Tx) error) bool {
	e.t.Helper()
	ctx, mark := graph.WithChangeMark(e.t.Context())
	if err := dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error { return f(ctx, tx) }); err != nil {
		e.t.Fatal(err)
	}
	return mark.Changed()
}

func TestClosingThePreviousAddressLeavesTheNewGateway(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	in := e.input(web)
	here, there := e.cluster("here", in.Target), e.cluster("there")
	webGateway, vpnGateway := e.gateway(web, here), e.gateway(vpn, here)
	e.gateway(web, there)

	var frontend uuid.UUID
	if e.marked(func(ctx context.Context, tx pgx.Tx) (err error) {
		frontend, err = e.writer.Create(ctx, tx, in)
		return err
	}) {
		t.Error("a create of an ingress changed the position")
	}
	ingress := e.ingressOf(frontend)
	e.wantScopes("create", ingress, webGateway)

	regroup := func(group entity.RuntimeID) bool {
		return e.marked(func(ctx context.Context, tx pgx.Tx) error {
			return e.writer.Regroup(ctx, tx, ingressclaim.Regroup{Target: in.Target, Frontend: frontend, Group: group, Protocol: ingressclaim.ProtocolHTTP})
		})
	}
	closePrevious := func() bool {
		return e.marked(func(ctx context.Context, tx pgx.Tx) error { return e.writer.ClosePrevious(ctx, tx, frontend) })
	}
	e.exec(`UPDATE ingress_frontends SET state = 'applied', url = 'https://app.web' WHERE id = $1`, frontend)
	if !regroup(vpn) {
		t.Error("a move did not change the position")
	}
	e.wantScopes("move", ingress, webGateway, vpnGateway)
	if !closePrevious() {
		t.Error("the close did not change the position")
	}
	e.wantScopes("close", ingress, vpnGateway)
	if closePrevious() {
		t.Error("a second close changed the position")
	}
	e.wantScopes("second close", ingress, vpnGateway)

	// A previous address that was never written is not open.
	e.exec(`UPDATE ingress_frontends SET url = NULL WHERE id = $1`, frontend)
	regroup(web)
	e.wantScopes("move of an unwritten address", ingress, webGateway)

	// A second frontend of an ingress there is changes the position.
	more := in
	more.Group = vpn
	if !e.marked(func(ctx context.Context, tx pgx.Tx) error {
		_, err := e.writer.Create(ctx, tx, more)
		return err
	}) {
		t.Error("a second frontend did not change the position")
	}
	e.wantScopes("second frontend", ingress, webGateway, vpnGateway)
}

func TestRemovingFrontendsLeavesTheGateways(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	session := e.sessionInput(web, "app")
	deployment := e.input(web)
	here := e.cluster("here", session.Target, deployment.Target)
	webGateway, vpnGateway := e.gateway(web, here), e.gateway(vpn, here)
	create := func(in ingressclaim.Input) uuid.UUID {
		id, err := e.create(in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// The end of a session removes the frontend with no external object and releases the other.
	written := create(session)
	other := session
	other.Group = vpn
	create(other)
	e.written(written)
	ingress := e.ingressOf(written)
	e.wantScopes("session", ingress, webGateway, vpnGateway)
	if err := e.release(session.Target, "terminated"); err != nil {
		t.Fatal(err)
	}
	e.wantScopes("end of the session", ingress, webGateway)

	// The removal of a released frontend takes its ingress gateway.
	kept := create(deployment)
	more := deployment
	more.Group = vpn
	released := create(more)
	ingress = e.ingressOf(kept)
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		return e.writer.ReleaseFrontend(t.Context(), tx, deployment.Target, released)
	})
	if err != nil {
		t.Fatal(err)
	}
	e.wantScopes("release", ingress, webGateway, vpnGateway)
	for range 2 {
		e.marked(func(ctx context.Context, tx pgx.Tx) error {
			_, err := e.writer.RemoveReleased(ctx, tx, released, running{})
			return err
		})
		e.wantScopes("removal", ingress, webGateway)
	}
}

func TestTwoAddressesOfANewIngressLeaveThePosition(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn, lan := e.group("web"), e.group("vpn"), e.group("lan")
	in := e.input(web)
	here := e.cluster("here", in.Target)
	gateways := []uuid.UUID{e.gateway(web, here), e.gateway(vpn, here), e.gateway(lan, here)}

	var frontend uuid.UUID
	if e.marked(func(ctx context.Context, tx pgx.Tx) (err error) {
		first := in
		first.Made = &ingressclaim.NewIngresses{}
		if frontend, err = e.writer.Create(ctx, tx, first); err != nil {
			return err
		}
		second := first
		second.Group = vpn
		_, err = e.writer.Create(ctx, tx, second)
		return err
	}) {
		t.Error("a create of an ingress with two addresses changed the position")
	}
	ingress := e.ingressOf(frontend)
	e.wantScopes("create", ingress, gateways[0], gateways[1])

	if !e.marked(func(ctx context.Context, tx pgx.Tx) error {
		third := in
		third.Group, third.Made = lan, &ingressclaim.NewIngresses{}
		_, err := e.writer.Create(ctx, tx, third)
		return err
	}) {
		t.Error("an address added to an ingress did not change the position")
	}
	e.wantScopes("add", ingress, gateways...)
}

func TestTheFirstClusterOfAResourceGroupTakesItsGateways(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web := e.group("web")
	in := e.input(web)
	frontend, err := e.create(in)
	if err != nil {
		t.Fatal(err)
	}
	ingress := e.ingressOf(frontend)
	// The group of the target gets its cluster by a write that syncs nothing.
	here := e.cluster("here", in.Target)
	gateway := e.gateway(web, here)
	e.wantScopes("before", ingress)

	var resourceGroup uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM resource_groups WHERE execution_environment_id = $1`, here).Scan(&resourceGroup); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE ingress_frontends SET state = 'failed' WHERE id = $1`, frontend)
	err = dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return e.writer.PendResourceGroup(t.Context(), tx, resourceGroup) })
	if err != nil {
		t.Fatal(err)
	}
	e.wantScopes("first cluster", ingress, gateway)
	var state string
	if err := e.pool.QueryRow(t.Context(), `SELECT state FROM ingress_frontends WHERE id = $1`, frontend).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Errorf("state = %s, want pending", state)
	}
}
