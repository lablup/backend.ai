package deploymentstore_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// ingressGatewayGroup adds a group with the port 8443 in its pool, allowed to the domain and the
// project when allowed.
func (e *env) ingressGatewayGroup(t *testing.T, purpose string, allowed bool) ingressgatewaygroupentity.IngressGatewayGroupID {
	t.Helper()
	id := e.scan(t, `INSERT INTO ingress_gateway_groups (name, purpose, network, https_ports)
		VALUES ($1, $2, 'external', '{8443}') RETURNING id`, "ig"+suffix(), purpose)
	if allowed {
		e.exec(t, `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
			VALUES ($1, 'domain', $2), ($1, 'project', $3)`, id, e.domain, e.project)
	}
	return entity.NewID[ingressgatewaygroupentity.Kind](id)
}

func (e *env) createWithFrontends(t *testing.T, name string, frontends []deployment.FrontendInput) (deployment.Deployment, error) {
	t.Helper()
	open, port := true, int32(8000)
	in := revisionOfPorts(e.image(t), 8000, 9000)
	in.Ports = append(in.Ports, deployment.Port{Port: 5900, Protocol: deployment.PortTCP})
	return e.store.Create(e.admin, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
		Name: name, OpenToPublic: &open, RoutePort: &port, Frontends: frontends, Revision: in,
	})
}

// addresses is the frontends of the deployment as group:name:port:target port.
func (e *env) addresses(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	var out string
	err := e.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(f.ingress_gateway_group_id::text || ':' || f.subdomain || ':' || f.port || ':' || b.port,
			',' ORDER BY f.ingress_gateway_group_id), '')
		FROM ingress_backends b
		JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
		WHERE b.entity_type = 'deployment' AND b.entity_id = $1`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCreateWithIngressFrontends(t *testing.T) {
	e := newEnv(t)
	first, second := e.ingressGatewayGroup(t, "authenticated", true), e.ingressGatewayGroup(t, "public", true)
	name, port := "chosen", 8443

	// The public setting and the route port of the request are not read with a list.
	empty, err := e.createWithFrontends(t, "empty", []deployment.FrontendInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.addresses(t, empty.ID); got != "" {
		t.Errorf("frontends of an empty list = %q", got)
	}
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1 AND NOT open_to_public AND route_port IS NULL`, empty.ID.UUID()); n != 1 {
		t.Error("the row of a create with a list keeps a public setting or a port")
	}

	d, err := e.createWithFrontends(t, "two", []deployment.FrontendInput{
		{GroupID: second, TargetPort: 9000, Subdomain: &name, Port: &port},
		{GroupID: first, TargetPort: 8000, Subdomain: &name},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := first.UUID().String() + ":chosen:443:8000," + second.UUID().String() + ":chosen:8443:9000"
	if got := e.addresses(t, d.ID); got != want {
		t.Errorf("frontends = %q, want %q", got, want)
	}
}

// A preset that opens its deployments to the public is not read with a list.
func TestCreateWithIngressFrontendsDoesNotReadThePreset(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		name      string
		frontends []deployment.FrontendInput
		want      string
	}{
		{name: "no-list", want: "public:first"},
		{name: "empty-list", frontends: []deployment.FrontendInput{}},
	} {
		in := e.modelInput(t)
		preset := entity.NewID[entity.DeploymentPresetKind](e.scan(t, `INSERT INTO deployment_revision_presets
				(runtime_variant_id, name, rank, image_id, resource_opts, open_to_public)
			VALUES ($1, $2, 1, $3, '{}', true) RETURNING id`, e.variant, "open"+suffix(), in.Revision.ImageID.UUID()))
		in.Name, in.Frontends, in.Revision.PresetID = c.name, c.frontends, &preset
		d, err := e.store.CreateModel(e.admin, in, noFile())
		if err != nil {
			t.Fatal(err)
		}
		if got := e.frontends(t, d.ID); got != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCreateRefusesAnIngressFrontend(t *testing.T) {
	e := newEnv(t)
	group, denied := e.ingressGatewayGroup(t, "authenticated", true), e.ingressGatewayGroup(t, "authenticated", false)
	empty := e.ingressGatewayGroup(t, "authenticated", true)
	taken, free, again := "taken", "free", "again"
	pooled, outside := 8443, 9443
	if _, err := e.createWithFrontends(t, "holder", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Subdomain: &taken, Port: &pooled}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		frontends []deployment.FrontendInput
		kind      errcode.Kind
		path      string
	}{
		{"name-in-use", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Subdomain: &free}, {GroupID: group, TargetPort: 9000, Subdomain: &taken}},
			errcode.Conflict, "ingress_frontends[1].subdomain"},
		{"port-in-use", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Port: &pooled}},
			errcode.Conflict, "ingress_frontends[0].port"},
		{"group-not-allowed", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000}, {GroupID: denied, TargetPort: 8000}},
			errcode.InvalidInput, "ingress_frontends[1]"},
		{"target-not-http", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000}, {GroupID: group, TargetPort: 5900}},
			errcode.InvalidInput, "ingress_frontends[1].target_port"},
		{"target-not-served", []deployment.FrontendInput{{GroupID: group, TargetPort: 1234}},
			errcode.InvalidInput, "ingress_frontends[0].target_port"},
		{"target-out-of-range", []deployment.FrontendInput{{GroupID: group, TargetPort: 0}},
			errcode.InvalidInput, "ingress_frontends[0].target_port"},
		{"port-not-in-the-pool", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Port: &outside}},
			errcode.InvalidInput, "ingress_frontends[0]"},
		{"same-name-twice", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Subdomain: &again}, {GroupID: group, TargetPort: 9000, Subdomain: &again}},
			errcode.Conflict, "ingress_frontends[1].subdomain"},
		{"same-port-twice", []deployment.FrontendInput{{GroupID: empty, TargetPort: 8000, Port: &pooled}, {GroupID: empty, TargetPort: 9000, Port: &pooled}},
			errcode.Conflict, "ingress_frontends[1].port"},
		{"preferred-with-no-free-port", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Port: &pooled, Enforcement: deployment.PortPreferred}},
			errcode.Conflict, "ingress_frontends[0]"},
		{"same-app-twice", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000}, {GroupID: group, TargetPort: 8000}},
			errcode.Conflict, "ingress_frontends[1].target_port"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.createWithFrontends(t, c.name, c.frontends)
			wantKind(t, err, c.kind)
			var fields entityext.FieldErrors
			if !errors.As(err, &fields) || fields[0].Path != c.path {
				t.Errorf("field errors = %v, want %s", fields, c.path)
			}
			if n := e.count(t, `SELECT count(*) FROM deployments WHERE name = $1`, c.name); n != 0 {
				t.Errorf("deployments = %d", n)
			}
			if n := e.count(t, `SELECT count(*) FROM ingress_frontends`); n != 1 {
				t.Errorf("frontends = %d, want the one of the holder", n)
			}
		})
	}
}

// A refusal names the place of the item in the list, not the order of the claims.
func TestCreateNamesThePlaceOfTheItemInTheList(t *testing.T) {
	e := newEnv(t)
	low, high := e.ingressGatewayGroup(t, "authenticated", true), e.ingressGatewayGroup(t, "authenticated", true)
	if low.UUID().String() > high.UUID().String() {
		low, high = high, low
	}
	pooled := 8443
	if _, err := e.createWithFrontends(t, "holder", []deployment.FrontendInput{{GroupID: high, TargetPort: 8000, Port: &pooled}}); err != nil {
		t.Fatal(err)
	}
	_, err := e.createWithFrontends(t, "late", []deployment.FrontendInput{{GroupID: high, TargetPort: 8000, Port: &pooled}, {GroupID: low, TargetPort: 8000}})
	wantKind(t, err, errcode.Conflict)
	var fields entityext.FieldErrors
	if !errors.As(err, &fields) || fields[0].Path != "ingress_frontends[0].port" {
		t.Errorf("field errors = %v", fields)
	}
}

// waitForALock returns once a transaction of the database waits for a lock.
func (e *env) waitForALock(t *testing.T) {
	t.Helper()
	e.exec(t, `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock');
		PERFORM pg_sleep(0.01);
		PERFORM pg_stat_clear_snapshot();
	END LOOP;
	IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock') THEN
		RAISE EXCEPTION 'nothing waits for a lock';
	END IF;
END $$`)
}

// A create claims the items in the order of their group ids, whatever the order of its list: a
// transaction that claims in that order does not deadlock with it.
func TestCreateClaimsInTheOrderOfTheGroups(t *testing.T) {
	e := newEnv(t)
	low, high := e.ingressGatewayGroup(t, "authenticated", true), e.ingressGatewayGroup(t, "authenticated", true)
	if low.UUID().String() > high.UUID().String() {
		low, high = high, low
	}
	other, err := e.createWithFrontends(t, "other", []deployment.FrontendInput{})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	name, target := "same", 8000
	take := func(ctx context.Context, tx pgx.Tx, group uuid.UUID) error {
		_, err := claim.Create(ctx, tx, ingressclaim.Input{
			Target: other.ID.Runtime(), TargetPort: &target, Group: entity.NewID[ingressgatewaygroupentity.Kind](group).Runtime(),
			Protocol: ingressclaim.ProtocolHTTP, Subdomain: &name,
		})
		return err
	}
	var wg sync.WaitGroup
	var created error
	// The transaction of the other claim is rolled back when the function returns, which lets
	// the create go on.
	func() {
		tx, err := e.pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		// The store runs a write again after a deadlock, so this transaction finds one first.
		if _, err := tx.Exec(t.Context(), `SET LOCAL deadlock_timeout = '10ms'`); err != nil {
			t.Fatal(err)
		}
		if err := take(t.Context(), tx, low.UUID()); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			_, created = e.createWithFrontends(t, "reversed", []deployment.FrontendInput{
				{GroupID: high, TargetPort: 8000, Subdomain: &name}, {GroupID: low, TargetPort: 8000, Subdomain: &name},
			})
		})
		e.waitForALock(t)
		if err := take(t.Context(), tx, high.UUID()); err != nil {
			t.Errorf("the claim in the order of the groups = %v", err)
		}
	}()
	wg.Wait()
	if created != nil {
		t.Errorf("create = %v", created)
	}
}

// A create with a list locks the project before the groups, the order of a link of a project to
// a group.
func TestCreateWithIngressFrontendsLocksTheProjectFirst(t *testing.T) {
	e := newEnv(t)
	group := e.ingressGatewayGroup(t, "authenticated", true)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SET LOCAL deadlock_timeout = '10ms'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT FROM projects WHERE id = $1 FOR SHARE`, e.project); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var created error
	wg.Go(func() {
		_, created = e.createWithFrontends(t, "linked", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000}})
	})
	e.waitForALock(t)
	_, locked := tx.Exec(t.Context(), `SELECT FROM ingress_gateway_groups WHERE id = $1 FOR NO KEY UPDATE`, group.UUID())
	if err := errors.Join(locked, tx.Commit(t.Context())); err != nil {
		t.Errorf("the lock of the group = %v", err)
	}
	wg.Wait()
	if created != nil {
		t.Errorf("create = %v", created)
	}
}

// A preferred port in use is replaced with a free one only after the strict items of the group
// have their ports, so it does not take one of them.
func TestCreateClaimsTheStrictPortsBeforeThePreferredOnes(t *testing.T) {
	e := newEnv(t)
	group := e.ingressGatewayGroup(t, "authenticated", true)
	e.exec(t, `UPDATE ingress_gateway_groups SET https_ports = '{8443,8444,8445}' WHERE id = $1`, group.UUID())
	taken, strict := 8443, 8444
	if _, err := e.createWithFrontends(t, "holder", []deployment.FrontendInput{{GroupID: group, TargetPort: 8000, Port: &taken}}); err != nil {
		t.Fatal(err)
	}
	d, err := e.createWithFrontends(t, "both", []deployment.FrontendInput{
		{GroupID: group, TargetPort: 8000, Port: &taken, Enforcement: deployment.PortPreferred},
		{GroupID: group, TargetPort: 9000, Port: &strict},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ target, port int }{{8000, 8445}, {9000, 8444}} {
		if n := e.count(t, `SELECT count(*) FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
				WHERE b.entity_id = $1 AND b.port = $2 AND f.port = $3`, d.ID.UUID(), c.target, c.port); n != 1 {
			t.Errorf("the frontend of %d is not on %d: %s", c.target, c.port, e.addresses(t, d.ID))
		}
	}
}
