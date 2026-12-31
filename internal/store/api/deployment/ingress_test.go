package deploymentstore_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
)

// frontends is the frontends of the deployment as purpose:port of the backend.
func (e *env) frontends(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	var out string
	err := e.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(g.purpose || ':' || coalesce(b.port::text, 'first'), ',' ORDER BY f.id), '')
		FROM ingress_backends b
		JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
		JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
		WHERE b.entity_type = 'deployment' AND b.entity_id = $1`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) frontendID(t *testing.T, id entity.DeploymentID) uuid.UUID {
	t.Helper()
	return e.scan(t, `SELECT f.id FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
		WHERE b.entity_id = $1`, id.UUID())
}

func TestCreateMakesTheIngressFrontend(t *testing.T) {
	e := newEnv(t)
	chosen := int32(8001)
	for _, c := range []struct {
		of   portsOf
		want string
	}{
		{portsOf{name: "public", open: true, ports: []int32{8000}}, "public:first"},
		{portsOf{name: "private", ports: []int32{8000, 8001}, port: &chosen}, "authenticated:8001"},
		{portsOf{name: "no-port"}, ""},
	} {
		d, err := e.createOfPorts(t, c.of)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.frontends(t, d.ID); got != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.of.name, got, c.want)
		}
	}
}

// A port that is not HTTP makes no frontend and is not opened to the public.
func TestARoutePortThatIsNotHTTP(t *testing.T) {
	e := newEnv(t)
	image := e.image(t)
	tcp := deployment.RevisionInput{ImageID: &image, Ports: []deployment.Port{
		{Port: 5900, Protocol: deployment.PortTCP}, {Port: 8000, Protocol: deployment.PortHTTP}}}
	create := func(name string, open bool, port *int32) (deployment.Deployment, error) {
		return e.store.Create(e.admin, deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
			Name: name, OpenToPublic: &open, RoutePort: port, Revision: tcp,
		})
	}
	_, err := create("open", true, nil)
	wantKind(t, err, errcode.InvalidInput)
	d, err := create("closed", false, nil)
	if err != nil || e.frontends(t, d.ID) != "" {
		t.Fatalf("create = %v, frontends = %q", err, e.frontends(t, d.ID))
	}
	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(true)})
	wantKind(t, err, errcode.InvalidInput)
	// A deployment with no frontend takes no change of the route port.
	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{RoutePort: patch.Set(int32(8000))})
	wantKind(t, err, errcode.Conflict)
	if got := e.frontends(t, d.ID); got != "" {
		t.Fatalf("frontends = %q", got)
	}
	// A frontend stays on an HTTP port.
	tcp.Ports = []deployment.Port{tcp.Ports[1], tcp.Ports[0]}
	web, err := create("web", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.store.Update(e.admin, web.ID, deployment.UpdateInput{RoutePort: patch.Set(int32(5900))})
	wantKind(t, err, errcode.InvalidInput)
}

// A deployment that has two frontends takes no change of the public setting or the port.
func TestAnUpdateOfADeploymentWithTwoFrontends(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000, 9000}})
	if err != nil {
		t.Fatal(err)
	}
	// The frontend of the second port shares port 443 with the first one.
	e.exec(t, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id),
		b AS (
			INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) SELECT entity_type, entity_id, 9000, id FROM i RETURNING ingress_id),
		f AS (INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port)
			SELECT b.ingress_id, g.id, 'second', 443 FROM b, ingress_gateway_groups g WHERE g.is_default AND g.purpose = 'authenticated'
			RETURNING id, ingress_gateway_group_id, subdomain, port),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			SELECT ingress_gateway_group_id, subdomain, id FROM f)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT ingress_gateway_group_id, port, id FROM f`, d.ID.UUID())
	for _, in := range []deployment.UpdateInput{{OpenToPublic: patch.Set(true)}, {RoutePort: patch.Set(int32(9000))}} {
		_, err = e.store.Update(e.admin, d.ID, in)
		wantKind(t, err, errcode.Conflict)
	}
}

// A change of the public setting moves the frontend to the other default group, and its tokens
// stay.
func TestOpenToPublicMovesTheFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	frontend := e.frontendID(t, d.ID)
	e.exec(t, `INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at)
		VALUES ((SELECT ingress_id FROM ingress_frontends WHERE id = $1), sha256('token'), now() + interval '1 hour')`, frontend)
	for _, c := range []struct {
		open bool
		want string
	}{{false, "authenticated:first"}, {true, "public:first"}} {
		if _, err := e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(c.open)}); err != nil {
			t.Fatal(err)
		}
		if got := e.frontends(t, d.ID); got != c.want || e.frontendID(t, d.ID) != frontend {
			t.Fatalf("open %v: frontends = %q", c.open, got)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_access_tokens WHERE ingress_id = (SELECT ingress_id FROM ingress_frontends WHERE id = $1)`, frontend); n != 1 {
		t.Fatalf("tokens = %d", n)
	}
	if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	e.terminateNow(t, d.ID)
	e.closeAddresses(t, d.ID)
	if _, err := e.store.Purge(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT (SELECT count(*) FROM ingress_backends) + (SELECT count(*) FROM ingress_frontends)`); n != 0 {
		t.Fatalf("rows of the ingress gateway after a purge = %d", n)
	}
}

// A domain or a project that may not use the default group of the setting takes no deployment
// with an HTTP port.
func TestAGroupTheProjectMayNotUse(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `DELETE FROM entity_ingress_gateway_group_relations r USING ingress_gateway_groups g
		WHERE g.id = r.ingress_gateway_group_id AND g.purpose = 'public' AND r.entity_type = 'project'`)
	_, err := e.createOfPorts(t, portsOf{name: "open", open: true, ports: []int32{8000}})
	wantKind(t, err, errcode.InvalidInput)
	d, err := e.createOfPorts(t, portsOf{name: "closed", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.store.Update(e.admin, d.ID, deployment.UpdateInput{OpenToPublic: patch.Set(true)})
	wantKind(t, err, errcode.InvalidInput)
	if got := e.frontends(t, d.ID); got != "authenticated:first" {
		t.Fatalf("frontends = %q", got)
	}
	in := e.world().GroupOf(t, "group", e.world().PlainComponent(t, "web", []int32{8000}))
	in.Components[0].Create.Frontends = []deployment.FrontendInput{e.world().Frontend(t, "public", 8000)}
	_, err = e.store.CreateDeploymentGroup(e.admin, in, nil)
	wantKind(t, err, errcode.InvalidInput)
}

// addRevision adds a revision to the deployment without activating it.
func (e *env) addRevision(t *testing.T, id entity.DeploymentID, in deployment.RevisionInput) deployment.RevisionID {
	t.Helper()
	rev, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: id, Revision: in})
	if err != nil {
		t.Fatal(err)
	}
	return rev.ID
}

func (e *env) activate(id entity.DeploymentID, revision deployment.RevisionID) error {
	_, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: id, RevisionID: revision})
	return err
}

// An activation makes no frontend: not on a deployment made with none, with no revision port, or
// whose frontends were released.
func TestActivationMakesNoFrontend(t *testing.T) {
	for _, c := range []struct {
		name string
		make func(t *testing.T, e *env) entity.DeploymentID
	}{
		{name: "an empty list", make: func(t *testing.T, e *env) entity.DeploymentID {
			t.Helper()
			d, err := e.store.Create(e.admin, deployment.CreateInput{
				ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
				Name: "web", Frontends: []deployment.FrontendInput{}, Revision: revisionOfPorts(e.image(t), 8000),
			})
			if err != nil {
				t.Fatal(err)
			}
			return d.ID
		}},
		{name: "no port at the create", make: func(t *testing.T, e *env) entity.DeploymentID {
			t.Helper()
			d, err := e.createOfPorts(t, portsOf{name: "web"})
			if err != nil {
				t.Fatal(err)
			}
			return d.ID
		}},
		{name: "after a release", make: func(t *testing.T, e *env) entity.DeploymentID {
			t.Helper()
			d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
			if err != nil {
				t.Fatal(err)
			}
			e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, d.ID))
			e.closeAddresses(t, d.ID)
			return d.ID
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			id := c.make(t, e)
			in := revisionOfPorts(e.image(t), 8000)
			in.Activate = true
			e.addRevision(t, id, in)
			if err := e.activate(id, e.addRevision(t, id, revisionOfPorts(e.image(t), 8000))); err != nil {
				t.Fatal(err)
			}
			if got := e.frontends(t, id); got != "" {
				t.Fatalf("frontends = %q", got)
			}
		})
	}
}

// A revision with no port is taken by a deployment with no ingress and by one whose only
// ingress is wanted purged.
func TestActivationOfARevisionWithNoPortOverNoIngress(t *testing.T) {
	for _, c := range []struct {
		name  string
		ports []int32
	}{
		{name: "no ingress"},
		{name: "an ingress wanted purged", ports: []int32{8000}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d, err := e.createOfPorts(t, portsOf{name: "web", ports: c.ports})
			if err != nil {
				t.Fatal(err)
			}
			e.exec(t, `UPDATE ingresses SET desired_state = 'purged' WHERE entity_id = $1`, d.ID.UUID())
			if err := e.activate(d.ID, e.addRevision(t, d.ID, revisionOfPorts(e.image(t)))); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A revision that lacks the port of a frontend is refused until the frontend is released, and
// the released one does not count before it is removed.
func TestActivationRefusesAMissingFrontendPort(t *testing.T) {
	e := newEnv(t)
	chosen := int32(8000)
	d, err := e.createOfPorts(t, portsOf{name: "web", port: &chosen, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	other := e.addRevision(t, d.ID, revisionOfPorts(e.image(t), 9000))
	err = e.activate(d.ID, other)
	wantKind(t, err, errcode.Conflict)
	if msg := err.Error(); !strings.Contains(msg, "port 8000") || !strings.Contains(msg, "release the ingress frontends") {
		t.Fatalf("activation = %v", err)
	}
	if got := e.frontends(t, d.ID); got != "authenticated:8000" {
		t.Fatalf("frontends = %q", got)
	}
	e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, d.ID))
	if err := e.activate(d.ID, other); err != nil {
		t.Fatalf("after the release: %v", err)
	}
	e.closeAddresses(t, d.ID)
	if err := e.activate(d.ID, e.addRevision(t, d.ID, revisionOfPorts(e.image(t), 9000))); err != nil {
		t.Fatalf("after the removal: %v", err)
	}
	if got := e.frontends(t, d.ID); got != "" {
		t.Fatalf("frontends = %q", got)
	}
}

// A frontend of the first port takes a revision with another HTTP first port, and not one whose
// first port is not HTTP, before the first revision is served too.
func TestActivationOfAFirstPortFrontendTakesAnyPort(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	image := e.image(t)
	tcp := deployment.RevisionInput{ImageID: &image, Ports: []deployment.Port{{Port: 5900, Protocol: deployment.PortTCP}}}
	wantKind(t, e.activate(d.ID, e.addRevision(t, d.ID, tcp)), errcode.Conflict)
	if err := e.activate(d.ID, e.addRevision(t, d.ID, revisionOfPorts(e.image(t), 9000))); err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, d.ID); got != "authenticated:first" {
		t.Fatalf("frontends = %q", got)
	}
}

// Going back to the served revision is taken whatever the frontends send to.
func TestActivationBackToTheCurrentRevision(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	served := e.targetRevision(t, d.ID)
	e.serve(t, d.ID, served.UUID())
	in := revisionOfPorts(e.image(t), 8000)
	in.Activate = true
	e.addRevision(t, d.ID, in)
	if err := e.activate(d.ID, served); err != nil {
		t.Fatal(err)
	}
}

// A releasing frontend does not hold an activation back, and the activation makes no other.
func TestAnActivationWithAReleasingFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, d.ID))
	in := revisionOfPorts(e.image(t), 8000)
	in.Activate = true
	e.addRevision(t, d.ID, in)
	if n := e.count(t, `SELECT count(*) FROM ingress_frontends WHERE state <> 'releasing'`); n != 0 {
		t.Fatalf("frontends made = %d", n)
	}
}

// A release leaves the ingress, so a revision with no port is refused until the ingress is
// deleted, while one with a port is taken.
func TestAnActivationAfterTheReleaseOfTheFrontend(t *testing.T) {
	for _, c := range []struct {
		name  string
		ports []int32
		want  errcode.Kind
	}{
		{name: "a port", ports: []int32{8000}},
		{name: "no port", want: errcode.Conflict},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
			if err != nil {
				t.Fatal(err)
			}
			e.exec(t, `UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, e.frontendID(t, d.ID))
			e.closeAddresses(t, d.ID)
			err = e.activate(d.ID, e.addRevision(t, d.ID, revisionOfPorts(e.image(t), c.ports...)))
			if c.want == "" && err != nil {
				t.Fatal(err)
			}
			if c.want != "" {
				wantKind(t, err, c.want)
			}
		})
	}
}

// serve makes revision the one the primary replica group of the deployment serves.
func (e *env) serve(t *testing.T, id entity.DeploymentID, revision uuid.UUID) {
	t.Helper()
	e.exec(t, `UPDATE replica_groups SET current_revision_id = $2
		WHERE id = (SELECT primary_replica_group_id FROM deployments WHERE id = $1)`, id.UUID(), revision)
}

// A public deployment whose port is not HTTP has no frontend, as the migration leaves it, and
// still takes revisions.
func TestAPublicDeploymentWithNoFrontendTakesARevisionThatIsNotHTTP(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", open: true, ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `DELETE FROM ingress_frontends`)
	e.exec(t, `UPDATE deployment_revision_ports SET protocol = 'tcp'`)
	e.serve(t, d.ID, e.targetRevision(t, d.ID).UUID())
	image := e.image(t)
	in := deployment.RevisionInput{ImageID: &image, Activate: true, Ports: []deployment.Port{{Port: 5900, Protocol: deployment.PortTCP}}}
	if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: in}); err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, d.ID); got != "" {
		t.Fatalf("frontends = %q", got)
	}
}

// A bulk update that moves frontends both ways takes the locks of both default marks before the
// lock of any group, so that a move of a default mark does not deadlock with it.
func TestABulkUpdateAndADefaultMoveDoNotDeadlock(t *testing.T) {
	e := newEnv(t)
	var ids []entity.DeploymentID
	for _, c := range []portsOf{{name: "opened", ports: []int32{8000}}, {name: "closed", open: true, ports: []int32{8000}}} {
		d, err := e.createOfPorts(t, c)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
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
	if err := ingressuse.New().LockDefault(t.Context(), tx, "authenticated"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var updated error
	var failed int
	wg.Go(func() {
		res, err := e.store.PartialBulkUpdate(e.admin, []deployment.UpdateItem{
			{ID: ids[0], Input: deployment.UpdateInput{OpenToPublic: patch.Set(true)}},
			{ID: ids[1], Input: deployment.UpdateInput{OpenToPublic: patch.Set(false)}},
		})
		updated, failed = err, len(res.Failed)
	})
	e.exec(t, `DO $$ BEGIN
	FOR i IN 1..1000 LOOP
		EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock');
		PERFORM pg_sleep(0.01);
		PERFORM pg_stat_clear_snapshot();
	END LOOP;
	IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock') THEN
		RAISE EXCEPTION 'the update did not wait';
	END IF;
END $$`)
	_, locked := tx.Exec(t.Context(), `SELECT FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated' FOR UPDATE`)
	if err := errors.Join(locked, tx.Commit(t.Context())); err != nil {
		t.Errorf("the move of the default mark = %v", err)
	}
	wg.Wait()
	if updated != nil || failed != 0 {
		t.Errorf("update = %v, failed = %d", updated, failed)
	}
}

// A weight promoted by hand makes the frontend pending, and the same weight again does not.
func TestUpdateGroupWeightPendsTheFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	target := e.replicaGroup(t, d.ID, e.revision(t, d.ID, 2))
	e.exec(t, `UPDATE replica_groups SET traffic_weight = 0 WHERE id = $1`, target)
	e.exec(t, `UPDATE deployments SET strategy = 'blue_green', strategy_settings = '{}', target_replica_group_id = $2 WHERE id = $1`, d.ID.UUID(), target)
	frontend := e.frontendID(t, d.ID)
	state := func(want string) {
		t.Helper()
		if n := e.count(t, `SELECT count(*) FROM ingress_frontends WHERE id = $1 AND state = $2`, frontend, want); n != 1 {
			t.Fatalf("the frontend is not %s", want)
		}
	}
	for _, c := range []struct {
		weight int32
		want   string
	}{{0, "applied"}, {40, "pending"}, {40, "applied"}} {
		e.exec(t, `UPDATE ingress_frontends SET state = 'applied' WHERE id = $1`, frontend)
		if _, err := e.store.UpdateGroupWeight(e.admin, entity.NewID[deployment.ReplicaGroupKind](target), c.weight); err != nil {
			t.Fatal(err)
		}
		state(c.want)
	}
}
